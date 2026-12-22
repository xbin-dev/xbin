import Observation
import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer

// Recent media (D398; the web's web/agent-media.js): the images this
// session's agent and its sub-agents read, as far as this screen has read
// the log. What the transcript holds, and — on a shelf of 64 MB of pictures
// — what it let go of since; older ones a page at a time with Load older,
// folded for their images alone, the transcript staying where it is.
//
// Sub-agents: Claude's Task calls run in this log. One xbin started (D345)
// is a session of its own: its newest page is read when the gallery opens,
// by the same routes and rights as its own tab.
//
// A read that reported a path alone (Codex, xbin Agent): the file as it is
// now, asked of the tile's own file route when the path lies in the tile
// and the person asks; its bytes say whether it is an image, and it is never
// called what the agent saw.

@MainActor
@Observable
final class AgentMediaModel {
    /// A path's file as it is now.
    enum NowFile: Equatable {
        case loading
        case ok(ToolImage)
        /// Why there is none, in words.
        case none(String)
    }

    /// The large view on one image; `alone`: a picture that is on no shelf.
    struct Large: Identifiable {
        let id: String
    }

    @ObservationIgnored weak var screen: AgentScreenModel?
    @ObservationIgnored private var shelf = MediaShelf()
    /// Newest first.
    private(set) var items: [MediaItem] = []
    private(set) var counts = (all: 0, own: 0, sub: 0)
    /// "Load older" is on its way.
    private(set) var busy = false
    /// Some sub-agents' sessions could not be read.
    private(set) var partial = false
    private(set) var files: [String: NowFile] = [:]
    var gallery = false
    var large: Large?

    /// The oldest seq "Load older" read back to (0: none yet), and whether more lies before it.
    private var back: UInt64 = 0
    private var more = false
    @ObservationIgnored private var kids: [String: Bool] = [:] // a sub-agent's session → read (false: it failed)
    @ObservationIgnored private var reading: Set<String> = []
    /// The call to show once the pop-ups are gone.
    @ObservationIgnored private var next: MediaItem?
    @ObservationIgnored private var epoch = 0

    private var tile: String { screen?.cwd ?? "" }
    private var agentName: String { screen?.rows.agentName ?? screen?.provider?.name ?? "The agent" }

    /// Another session's log: nothing of the last one's.
    func reset() {
        epoch += 1
        shelf = MediaShelf()
        items = []
        counts = (0, 0, 0)
        busy = false
        partial = false
        files = [:]
        back = 0
        more = false
        kids = [:]
        reading = []
    }

    /// What the transcript holds now (after every change of it).
    func take(_ list: [TranscriptItem]) { put(Media.items(list, who: agentName, tile: tile), live: true) }

    private func put(_ list: [MediaItem], live: Bool = false) {
        guard shelf.put(list, live: live) else { return }
        items = shelf.items
        counts = shelf.counts
    }

    // MARK: the pop-ups

    func open() {
        gallery = true
        Task { await children() }
    }

    /// A call's picture, large, the others beside it.
    func open(_ call: String, _ index: Int) { large = Large(id: "\(call):\(index)") }

    /// The large view turns over these: every item with a picture to show.
    var drawable: [MediaItem] { items.filter { picture($0) != nil } }

    /// An item's picture: its own, or — once asked for — its file as it is now.
    func picture(_ it: MediaItem) -> ToolImage? {
        if let i = it.image { return i }
        if case .ok(let i)? = files[it.path] { return i }
        return nil
    }

    func standing(_ it: MediaItem) -> MediaStanding { it.image == nil && picture(it) != nil ? .now : it.standing }

    /// Shows an item's call: the pop-ups close first.
    func goTo(_ it: MediaItem) {
        next = it
        large = nil
        gallery = false
    }

    /// The call asked for with ``goTo(_:)``, once nothing covers the transcript.
    func takeNext() -> MediaItem? { defer { next = nil }; return next }

    // MARK: older pages, for their images alone

    /// (the transcript reads older pages too as its reader nears the top: whichever went further back knows)
    var canOlder: Bool {
        guard let rows = screen?.rows, screen?.sessionID != nil else { return false }
        return back > 0 && back < rows.window.firstSeq ? more : rows.hasOlder
    }

    func older() async {
        guard let screen, let id = screen.sessionID, !busy, canOlder else { return }
        busy = true
        let e = epoch, first = screen.rows.window.firstSeq, before = back > 0 ? min(back, first) : first, who = agentName, tile = self.tile
        do {
            let (list, from, older) = try await Self.page(screen.client, id, before: before, who: who, tile: tile, limit: AgentScreenModel.pageLimit)
            guard e == epoch else { return }
            if from > 0 { back = from }
            more = older && from > 0
            put(list)
        } catch {
            guard e == epoch else { return } // the button stays: asked again
        }
        busy = false
    }

    /// A page of a session's log read and folded off the main thread.
    private nonisolated static func page(_ client: AgentClient, _ id: String, before: UInt64 = 0, who: String, sub: Bool = false, from: String = "",
                                         tile: String, limit: Int) async throws -> ([MediaItem], UInt64, Bool) {
        let p: EventsPage
        do {
            p = try await client.page(id, before: before, limit: limit)
        } catch let e as AgentAPIError where e.isNotFound && sub {
            p = try await client.historyPage(id, limit: limit).page // one that ended
        }
        let fold = AgentTranscript(seed: p.state, events: p.events)
        return (Media.items(fold.items, who: who, sub: sub, from: from, tile: tile), p.events.first?.seq ?? 0, p.hasOlder ?? false)
    }

    // MARK: sub-agents that are sessions of their own

    private func children() async {
        guard let screen else { return }
        let e = epoch, tile = self.tile, client = screen.client
        for (id, label) in Media.children(screen.rows.window.items) where !reading.contains(id) {
            reading.insert(id)
            let r = try? await Self.page(client, id, who: MediaWords.subWho(label), sub: true, from: id, tile: tile, limit: AgentScreenModel.pageLimit)
            guard e == epoch else { return }
            reading.remove(id)
            kids[id] = r != nil
            if let r { put(r.0) }
        }
        partial = kids.values.contains(false)
    }

    // MARK: the file as it is now

    /// Whether there is a way to a path's file: it lies in the session's tile.
    func reachable(_ path: String) -> Bool { !Media.tileFile(path, tile: tile).isEmpty }

    func openNow(_ path: String) {
        let rel = Media.tileFile(path, tile: tile)
        guard let screen, !rel.isEmpty else { return }
        switch files[path] {
        case .loading?, .ok?: return
        default: break
        }
        files[path] = .loading
        let e = epoch, auth = screen.workspace.auth, tile = self.tile.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        Task {
            var got: NowFile?
            if let r = try? await auth.send(APIRequest("GET", "/c/\(URLComponent.encodePath(tile))/\(URLComponent.encodePath(rel))")) {
                if r.isSuccess {
                    let body = r.body
                    got = await Task.detached { ToolImage(data: body) }.value.map(NowFile.ok) ?? .none(MediaWords.bad)
                } else {
                    got = .none(r.status == 404 ? MediaWords.gone : MediaWords.refused)
                }
            }
            guard e == epoch else { return }
            files[path] = got // (nil: no answer — the button is back)
        }
    }
}

extension AgentScreenModel {
    /// A picture's call, opened and in view: older pages are read until it
    /// is held; one below what is loaded comes with the tail.
    func show(call it: MediaItem) async {
        awaited = it.row
        guard let feed else { return reveal(it) }
        if rows.index(of: it.row) == nil, let seq = UInt64(it.row.dropFirst(4)), seq > rows.window.firstSeq { await feed.jumpToLatest() }
        for _ in 0..<200 {
            rows.apply(await feed.window, ended: feedEnded)
            if rows.index(of: it.row) != nil { break }
            guard await feed.loadOlder() else { break }
        }
        reveal(it)
    }

    private func reveal(_ it: MediaItem) {
        guard let i = rows.index(of: it.row) else { awaited = nil; return }
        rows.setOpen(rows.rows[i], true)
        if it.call != it.row { openNested.insert(it.call) }
        jump = TranscriptJump(token: UUID().uuidString, target: .row(it.row))
    }
}

// MARK: - a call's card

/// What an image read's line ends with: the picture, small, and its size
/// (more than one: how many). The size is under it where the line is narrow;
/// at the accessibility text sizes both are under the title, and larger.
struct CallThumbnail: View {
    let tool: ToolCall
    @Environment(\.horizontalSizeClass) private var width
    @Environment(\.dynamicTypeSize) private var type

    var body: some View {
        if let first = tool.images.first {
            let words = Media.sizeWords(tool), big = type.isAccessibilitySize
            let box = big ? CGSize(width: 128, height: 80) : CGSize(width: 46, height: 28)
            let layout = big ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
                : width == .compact ? AnyLayout(VStackLayout(alignment: .trailing, spacing: 2)) : AnyLayout(HStackLayout(spacing: 8))
            layout {
                PictureView(image: first, side: box.width, fill: true, small: true)
                    .frame(width: box.width, height: box.height)
                    .clipShape(.xbinPlate)
                    .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
                if !words.isEmpty {
                    Text(verbatim: words).font(width == .compact ? .caption2 : .caption).foregroundStyle(XbinColor.muted)
                        .lineLimit(1).minimumScaleFactor(0.5)
                        .fixedSize(horizontal: !big, vertical: false) // (the largest text keeps to the card)
                }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: MediaSpoken.picture(tool.images.count > 1 ? words : "", first)))
        }
    }
}

/// What VoiceOver says of a picture: sizes in words ("1600 by 900").
enum MediaSpoken {
    static func size(_ i: ToolImage) -> String { i.width > 0 && i.height > 0 ? "\(i.width) by \(i.height)" : "" }
    static func picture(_ count: String, _ i: ToolImage) -> String {
        count.isEmpty ? ["picture", size(i)].filter { !$0.isEmpty }.joined(separator: ", ") : count
    }
    static func item(_ it: MediaItem, _ i: ToolImage?, _ standing: MediaStanding) -> String {
        [it.name, i.map(size) ?? "", MediaWords.readBy(MediaWords.time(it.at), it.who), standing.words].filter { !$0.isEmpty }.joined(separator: ", ")
    }
}

/// Whether a picture is what the agent saw, in a glyph and words.
struct StandingLabel: View {
    let standing: MediaStanding
    var body: some View {
        Label { Text(verbatim: standing.words).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: standing == .seen ? "eye" : "info.circle") }
            .labelStyle(.titleAndIcon)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: standing.words))
            .accessibilityIdentifier("media-standing:\(standing.rawValue)")
    }
}

/// An opened call's pictures, each with its facts; a tap shows it large. For
/// a read that reported a path alone: that, and the file as it is now.
struct CallImagesView: View {
    let tool: ToolCall
    let media: AgentMediaModel

    var body: some View {
        let list = Media.images(of: tool)
        VStack(alignment: .leading, spacing: 12) {
            if list.isEmpty, tool.otherImages > 0 {
                note(MediaWords.other, "media-other")
            }
            ForEach(list, id: \.index) { x in
                if let i = x.image {
                    shot(i, .seen, x)
                } else {
                    switch media.files[x.path] {
                    case .ok(let i)?: shot(i, .now, x)
                    case .none(let why)?:
                        note(MediaWords.pathLong, "media-path-alone")
                        note(why, "media-now-none")
                    case .loading?:
                        note(MediaWords.pathLong, "media-path-alone")
                        Text(verbatim: MediaWords.loading).font(.footnote).foregroundStyle(XbinColor.muted)
                    case nil:
                        note(MediaWords.pathLong, "media-path-alone")
                        if media.reachable(x.path) {
                            Button(MediaWords.open) { media.openNow(x.path) }
                                .font(.footnote)
                                .accessibilityIdentifier("media-open-now")
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func note(_ words: String, _ id: String) -> some View {
        Label { Text(verbatim: words).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: "info.circle") }
            .font(.footnote).foregroundStyle(XbinColor.muted)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier(id)
    }

    private func shot(_ i: ToolImage, _ standing: MediaStanding, _ x: CallImage) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Button { media.open(tool.id, x.index) } label: {
                PictureView(image: i, side: max(CallImagesView.tall, CGFloat(i.width) / CGFloat(max(1, i.height)) * CallImagesView.tall))
                    .modifier(ShotBox(width: i.width, height: i.height))
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(verbatim: "\(x.name), \(MediaSpoken.picture("", i))"))
            .accessibilityHint(Text(verbatim: MediaWords.show))
            .accessibilityIdentifier("media-shot:\(x.index)")
            FactsRow(i.facts).font(.caption).foregroundStyle(XbinColor.muted)
            StandingLabel(standing: standing).font(.caption).foregroundStyle(standing == .seen ? XbinColor.muted : XbinColor.text)
        }
    }

    /// The opened call's picture is at most this tall.
    static let tall: CGFloat = 260
}

/// A picture's box in a card: its own shape, never enlarged, at most 260 points tall and as wide as the card.
struct ShotBox: ViewModifier {
    let width: Int
    let height: Int
    func body(content: Content) -> some View {
        let w = CGFloat(width > 0 ? width : 462), h = CGFloat(height > 0 ? height : 260)
        let k = min(1, CallImagesView.tall / h)
        content
            .aspectRatio(w / h, contentMode: .fit)
            .frame(maxWidth: max(24, w * k), maxHeight: max(24, h * k))
            .clipShape(.xbinPlate)
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
            .contentShape(Rectangle())
    }
}

// MARK: - Recent media

/// The menu item beside Diagnose context: nothing while there is no image.
struct RecentMediaMenuItem: View {
    let media: AgentMediaModel
    var body: some View {
        if media.counts.all > 0 {
            Button { media.open() } label: {
                Label(MediaWords.button, systemImage: "photo.on.rectangle.angled")
                Text(verbatim: media.counts.all == 1 ? "1 image" : "\(media.counts.all) images")
            }
            .accessibilityIdentifier("recent-media")
        }
    }
}

/// The gallery and the large view over a session's screen, and the way back to a picture's call.
struct AgentMediaPopups: ViewModifier {
    let model: AgentScreenModel
    @State private var past: AgentHistoryTarget?
    @Environment(\.sessionTab) private var tab

    func body(content: Content) -> some View {
        let media = model.media
        content
            .sheet(isPresented: Binding(get: { media.gallery }, set: { media.gallery = $0 }), onDismiss: follow) {
                RecentMediaView(media: media).presentationSizing(.page)
            }
            .fullScreenCover(item: Binding(get: { media.gallery ? nil : media.large }, set: { media.large = $0 }), onDismiss: follow) { o in
                LargeMediaView(media: media, start: o.id)
            }
            .sheet(item: $past) { t in AgentHistorySheet(workspace: model.workspace, cwd: model.cwd, id: t.id) }
    }

    private func follow() {
        guard let it = model.media.takeNext() else { return }
        if it.from.isEmpty {
            Task { await model.show(call: it) }
        } else if model.workspace.sessions.contains(where: { $0.id == it.from }) {
            if tab?.show(other: it.from) != true { model.openSession(it.from) }
        } else {
            past = AgentHistoryTarget(id: it.from)
        }
    }
}

struct RecentMediaView: View {
    let media: AgentMediaModel
    @State private var filter = Filter.all
    @State private var large: AgentMediaModel.Large?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var type

    enum Filter: String, CaseIterable, Identifiable {
        case all, own, sub
        var id: String { rawValue }
    }

    var body: some View {
        let n = media.counts, both = n.own > 0 && n.sub > 0
        let list = !both || filter == .all ? media.items : media.items.filter { $0.sub == (filter == .sub) }
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if both {
                        Picker("Whose", selection: $filter) {
                            Text(verbatim: "\(MediaWords.all) \(n.all)").tag(Filter.all)
                            Text(verbatim: "\(MediaWords.own) \(n.own)").tag(Filter.own)
                            Text(verbatim: "\(MediaWords.sub) \(n.sub)").tag(Filter.sub)
                        }
                        .pickerStyle(.segmented)
                        .accessibilityIdentifier("media-filter")
                    }
                    if list.isEmpty {
                        Text(verbatim: MediaWords.noneHere).font(.callout).foregroundStyle(XbinColor.muted)
                    } else {
                        LazyVGrid(columns: [GridItem(.adaptive(minimum: type.isAccessibilitySize ? 280 : 156), spacing: 12, alignment: .top)], alignment: .leading, spacing: 16) {
                            ForEach(list) { it in MediaCell(media: media, item: it) { large = AgentMediaModel.Large(id: it.id) } }
                        }
                    }
                    foot
                }
                .padding(16)
            }
            .background(XbinColor.background)
            .navigationTitle(MediaWords.button)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }.accessibilityIdentifier("media-done")
                }
            }
        }
        .fullScreenCover(item: $large) { o in LargeMediaView(media: media, start: o.id) }
        #if DEBUG && canImport(Darwin)
        .overlay(alignment: .topLeading) { if MemoryProbe.on { MemoryProbeView() } }
        #endif
    }

    @ViewBuilder private var foot: some View {
        if media.canOlder || media.busy {
            HStack(spacing: 12) {
                Text(verbatim: MediaWords.notAll).font(.footnote).foregroundStyle(XbinColor.muted)
                Spacer(minLength: 0)
                Button(media.busy ? MediaWords.loading : MediaWords.older) { Task { await media.older() } }
                    .xbinSecondary()
                    .disabled(media.busy)
                    .accessibilityIdentifier("media-older")
            }
        }
        if media.partial {
            Text(verbatim: MediaWords.partial).font(.footnote).foregroundStyle(XbinColor.muted).accessibilityIdentifier("media-partial")
        }
    }
}

/// One image in the gallery: the picture, its file, who read it and when.
struct MediaCell: View {
    let media: AgentMediaModel
    let item: MediaItem
    let open: @MainActor () -> Void

    var body: some View {
        let it = item, pic = media.picture(it), standing = media.standing(it)
        VStack(alignment: .leading, spacing: 4) {
            if let pic {
                Button(action: open) {
                    box { PictureView(image: pic, side: 240).padding(4) }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: MediaSpoken.item(it, pic, standing)))
                .accessibilityHint(Text(verbatim: MediaWords.show))
                .accessibilityIdentifier("media-item:\(it.name)")
            } else {
                box { missing.padding(8) }
            }
            Group {
                Text(verbatim: it.name).font(.footnote.weight(.medium)).foregroundStyle(XbinColor.text).lineLimit(2).truncationMode(.middle)
                FactsRow([it.who, MediaWords.time(it.at)]).font(.caption).foregroundStyle(XbinColor.muted)
                if standing == .now { StandingLabel(standing: .now).font(.caption).foregroundStyle(XbinColor.muted) }
            }
            .accessibilityHidden(pic != nil) // (the picture's own label says all of it)
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }

    private func box<V: View>(@ViewBuilder _ inside: () -> V) -> some View {
        Color.clear
            .aspectRatio(4 / 3, contentMode: .fit)
            .overlay { inside() }
            .background(XbinColor.surface2)
            .clipShape(.xbinPlate)
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
            .contentShape(Rectangle())
    }

    @ViewBuilder private var missing: some View {
        VStack(spacing: 6) {
            Text(verbatim: MediaWords.path).font(.caption).foregroundStyle(XbinColor.muted)
            switch media.files[item.path] {
            case .loading?: Text(verbatim: MediaWords.loading).font(.caption).foregroundStyle(XbinColor.muted)
            case .none(let why)?: Text(verbatim: why).font(.caption).foregroundStyle(XbinColor.muted)
            case .ok?: EmptyView()
            case nil:
                if media.reachable(item.path) {
                    Button(MediaWords.open) { media.openNow(item.path) }.font(.caption)
                        .accessibilityIdentifier("media-item-now:\(item.name)")
                }
            }
        }
        .multilineTextAlignment(.center)
        .minimumScaleFactor(0.8)
    }
}

/// One image large: zoomed by hand, the newer and the older beside it.
struct LargeMediaView: View {
    let media: AgentMediaModel
    @State private var at: String
    @State private var actual = false
    @State private var drawn: UIImage?
    @State private var problem: PictureProblem?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var type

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
        .task(id: pic?.source.name ?? "") {
            drawn = nil
            problem = nil
            guard let pic else { return }
            do {
                // (never kept: one large picture at a time)
                drawn = try await PictureDecoder.shared.image(pic, side: PictureDecoder.largest, keep: false)
            } catch let p as PictureProblem {
                problem = p
            } catch {}
        }
        #if DEBUG && canImport(Darwin)
        .overlay(alignment: .topLeading) { if MemoryProbe.on { MemoryProbeView() } }
        #endif
    }

    private func go(_ d: Int, _ list: [MediaItem], _ i: Int?) {
        guard let i, list.indices.contains(i + d) else { return }
        actual = false
        at = list[i + d].id
    }

    @ViewBuilder private func stage(_ it: MediaItem?, _ pic: ToolImage?, turn: @escaping @MainActor (Int) -> Void) -> some View {
        ZStack {
            if let it, let pic, let drawn {
                let size = pic.width > 0 && pic.height > 0 ? CGSize(width: pic.width, height: pic.height) : drawn.size
                ZoomPicture(image: drawn, size: size, actual: $actual, label: MediaSpoken.item(it, pic, media.standing(it)), turn: turn)
            } else {
                Text(verbatim: problem?.words ?? MediaWords.loading).font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("media-large-wait")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .clipped()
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
            FactsRow((pic?.facts ?? []) + [MediaWords.readBy(MediaWords.time(it.at), it.who)]).font(.footnote).foregroundStyle(XbinColor.muted)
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
