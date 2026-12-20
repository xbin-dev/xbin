import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// A tile's icon wherever the app names the tile (D369; docs/tile-icons.md;
/// the web's `<bx-tile-icon>`, web/bx-tile-icon.js): the square plate xbind
/// serves (`GET /api/xbin/tile-icon`, D368), `points` wide, scaled with the
/// text beside it.
///
/// - the row has `iconImage`: the picture at the smallest served size at
///   least the drawn pixels, `ground=night` in dark mode — edge to edge,
///   square, never tinted, rounded or recoloured; a grey square of the same
///   size until it is there (nothing moves when it arrives);
/// - the row has none (not listed, an xbind before icons): `glyph`, the
///   app's mark as before — or nothing;
/// - `dim`: a switched-off tile, by opacity only.
///
/// Decorative beside a name (hidden from VoiceOver); with `label` it is an
/// image of that name (a plate standing alone).
struct TilePlate<Glyph: View>: View {
    let workspace: WorkspaceModel
    let path: String
    /// Where it stands, for the UI tests' probe (`row`, `card`, `bar`, …).
    var place: String = ""
    var dim = false
    var label: String? = nil
    let glyph: () -> Glyph

    @ScaledMetric private var unit: CGFloat
    private let points: CGFloat
    @Environment(\.colorScheme) private var scheme
    @Environment(\.displayScale) private var displayScale
    @State private var image: UIImage?
    @State private var shown = ""

    init(workspace: WorkspaceModel, path: String, points: CGFloat, relativeTo style: Font.TextStyle = .body,
         place: String = "", dim: Bool = false, label: String? = nil, @ViewBuilder glyph: @escaping () -> Glyph) {
        self.workspace = workspace
        self.path = path
        self.points = points
        self.place = place
        self.dim = dim
        self.label = label
        self.glyph = glyph
        _unit = ScaledMetric(wrappedValue: 1, relativeTo: style)
    }

    var body: some View {
        let side = (points * unit).rounded()
        let tile = TileIcon.owner(path, in: workspace.tile)
        switch TileIcon.state(tile) {
        case .none:
            glyph()
                .onAppear { TilePlateProbe.note(place, path, "glyph") }
        case .plate(let tag):
            let night = scheme == .dark
            let px = TileIcon.pixels(points: Double(side), scale: Double(displayScale))
            let req = TileIcon.path(tile: tile?.path ?? path, px: Double(px), tag: tag, night: night)
            let ready = image.flatMap { shown == req ? $0 : nil } ?? TileIconCache.shared.cached(workspace.id, req)
            Group {
                if let ready {
                    Image(uiImage: ready).resizable().interpolation(.high)
                } else {
                    Rectangle().fill(XbinColor.border)
                }
            }
            .frame(width: side, height: side)
            .opacity(dim ? 0.4 : 1)
            .modifier(PlateAccessibility(label: label))
            .task(id: req) {
                TilePlateProbe.note(place, path, ready == nil ? "wait" : Self.probe(px, night, dim))
                guard ready == nil else { image = ready; shown = req; return }
                if let got = await TileIconCache.shared.load(workspace, req) {
                    image = got
                    shown = req
                    TilePlateProbe.note(place, path, Self.probe(px, night, dim))
                } else {
                    TilePlateProbe.note(place, path, "failed")
                }
            }
        }
    }

    private static func probe(_ px: Int, _ night: Bool, _ dim: Bool) -> String {
        "ready \(px) \(night ? "night" : "day")" + (dim ? " dim" : "")
    }
}

extension TilePlate where Glyph == EmptyView {
    init(workspace: WorkspaceModel, path: String, points: CGFloat, relativeTo style: Font.TextStyle = .body,
         place: String = "", dim: Bool = false, label: String? = nil) {
        self.init(workspace: workspace, path: path, points: points, relativeTo: style, place: place, dim: dim,
                  label: label) { EmptyView() }
    }
}

private struct PlateAccessibility: ViewModifier {
    let label: String?
    func body(content: Content) -> some View {
        if let label {
            content.accessibilityElement(children: .ignore).accessibilityLabel(Text(verbatim: label))
                .accessibilityAddTraits(.isImage)
        } else {
            content.accessibilityHidden(true)
        }
    }
}

/// The plates' pictures by workspace and URL (the URL never changes while
/// the icon doesn't: its tag is in it — so nothing is ever revalidated):
/// kept in memory for the session and in Caches on the device, so Home and
/// a relaunch offline draw them at once. Fetched through the workspace's
/// own session (`WorkspaceAuth`: the tunnel where there is one), one
/// request per URL however many places ask.
@MainActor
final class TileIconCache {
    static let shared = TileIconCache()

    private var memory: [String: UIImage] = [:]
    private var waiting: [String: Task<UIImage?, Never>] = [:]
    /// What failed, and when: asked again after a minute, not on every draw.
    private var failed: [String: Date] = [:]
    private static let memoryCap = 400

    private static func key(_ workspace: String, _ req: String) -> String { workspace + "\n" + req }

    /// The picture if this device has it (memory, else Caches).
    func cached(_ workspace: String, _ req: String) -> UIImage? {
        let k = Self.key(workspace, req)
        if let m = memory[k] { return m }
        guard let d = try? Data(contentsOf: Self.file(workspace, req)), let img = UIImage(data: d) else { return nil }
        keep(k, img)
        return img
    }

    func load(_ w: WorkspaceModel, _ req: String) async -> UIImage? {
        let k = Self.key(w.id, req)
        if let m = cached(w.id, req) { return m }
        if let t = waiting[k] { return await t.value }
        if let at = failed[k], Date().timeIntervalSince(at) < 60 { return nil }
        let auth = w.auth
        let file = Self.file(w.id, req)
        let t = Task<UIImage?, Never> {
            guard let r = try? await auth.send(APIRequest("GET", req)), r.status == 200,
                  (r.header("content-type") ?? "").hasPrefix("image/png"), let img = UIImage(data: r.body) else { return nil }
            try? FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try? r.body.write(to: file, options: .atomic)
            return img
        }
        waiting[k] = t
        let img = await t.value
        waiting[k] = nil
        if let img { keep(k, img); failed[k] = nil } else { failed[k] = Date() }
        return img
    }

    /// Forget one workspace's pictures (it was removed from the app).
    func forget(_ workspace: String) {
        memory = memory.filter { !$0.key.hasPrefix(workspace + "\n") }
        try? FileManager.default.removeItem(at: Self.dir(workspace))
    }

    private func keep(_ k: String, _ img: UIImage) {
        if memory.count >= Self.memoryCap { memory.removeAll(keepingCapacity: true) }
        memory[k] = img
    }

    private static func dir(_ workspace: String) -> URL {
        FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("tile-icons", isDirectory: true)
            .appendingPathComponent(String(SHA256Hex.hex(Data(workspace.utf8)).prefix(24)), isDirectory: true)
    }

    static func file(_ workspace: String, _ req: String) -> URL {
        dir(workspace).appendingPathComponent(String(SHA256Hex.hex(Data(req.utf8)).prefix(32)) + ".png")
    }
}

/// The UI tests' view of the plates on screen (Debug's `-XbinPlateProbe
/// YES`): `<place>:<path>` → `wait`, `ready <px> <day|night>[ dim]`,
/// `glyph` or `failed`, read by an element of its own (TilePlateProbeView).
@MainActor
enum TilePlateProbe {
    #if DEBUG
    static let on = UserDefaults.standard.bool(forKey: "XbinPlateProbe")
    static var seen: [String: String] = [:]
    static var changed = 0
    #endif

    static func note(_ place: String, _ path: String, _ state: String) {
        #if DEBUG
        guard on, !place.isEmpty else { return }
        let k = place + ":" + path
        if seen[k] != state { seen[k] = state; changed += 1 }
        #endif
    }
}

#if DEBUG
/// The probe's element: its label lists every plate drawn so far, one
/// `place:path=state` a line, sorted (read again every half second).
struct TilePlateProbeView: View {
    @State private var text = "-"

    var body: some View {
        Text(verbatim: text).font(.system(size: 2)).opacity(0.02).frame(width: 4, height: 4)
            .allowsHitTesting(false)
            .accessibilityLabel(Text(verbatim: text))
            .accessibilityIdentifier("plate-probe")
            .task {
                while !Task.isCancelled {
                    let t = TilePlateProbe.seen.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }.joined(separator: "\n")
                    if !t.isEmpty, t != text { text = t }
                    try? await Task.sleep(nanoseconds: 500_000_000)
                }
            }
    }
}
#endif

/// A tile's screen's title (D369): its plate left of its name, as the web's
/// window title bar; where a phone's bar has no room for the name between
/// its buttons, the name narrows a little and then the plate stands alone,
/// named for VoiceOver. The screen keeps its `navigationTitle` (the bar's
/// identity, the next screen's way back).
struct TileBarTitle: View {
    let workspace: WorkspaceModel
    let path: String
    let title: String

    var body: some View {
        ViewThatFits(in: .horizontal) {
            row(scale: 1)
            row(scale: 0.8)
            TilePlate(workspace: workspace, path: path, points: 20, relativeTo: .headline, place: "bar", label: title)
        }
        .accessibilityIdentifier("tile-bar-title")
    }

    private func row(scale: CGFloat) -> some View {
        HStack(spacing: 6) {
            TilePlate(workspace: workspace, path: path, points: 20, relativeTo: .headline, place: "bar")
            Text(verbatim: title).font(.headline).lineLimit(1).minimumScaleFactor(scale)
        }
    }
}

extension View {
    /// The principal place of a tile's screen's bar: ``TileBarTitle``.
    func tileBarTitle(_ workspace: WorkspaceModel, _ path: String, _ title: String) -> some View {
        toolbar {
            ToolbarItem(placement: .principal) { TileBarTitle(workspace: workspace, path: path, title: title) }
        }
    }
}
