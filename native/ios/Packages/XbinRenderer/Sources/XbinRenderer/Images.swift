#if canImport(UIKit)
import QuickLook
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

// Images of a tree — `image` elements and message thumbnails — and their
// Quick Look previews (plans/native.md §8.2: the app loads tile-relative
// sources itself, with the tile's frame token; `data:` images are decoded
// here).

/// The images one tree shows: `data:` sources decoded here, anything else
/// fetched by the app (``XbinServices/imageData``) and kept in a small
/// cache, per tree — two tiles' `icons/logo.png` are different images.
@MainActor
public final class XbinImages {
    /// A loaded image and the bytes it came from (Quick Look previews the
    /// bytes, not a re-encoding).
    public struct Loaded {
        public let image: UIImage
        public let data: Data
    }

    private final class Box {
        let loaded: Loaded
        init(_ loaded: Loaded) { self.loaded = loaded }
    }

    private let load: (@MainActor (String) async throws -> Data)?
    private let cache = NSCache<NSString, Box>()

    /// `load` fetches a tile-relative source (nil: only `data:` images
    /// show).
    public init(load: (@MainActor (String) async throws -> Data)?) {
        self.load = load
        cache.countLimit = 64
        cache.totalCostLimit = 64 << 20 // (an agent's screenshots are megabytes each, D398)
    }

    /// The image at `src` when it is here already.
    func kept(_ src: String) -> Loaded? { Self.decode(src) ?? cache.object(forKey: src as NSString)?.loaded }

    /// The image at `src`, or nil when there is none or it can't be
    /// loaded or decoded.
    public func image(_ src: String) async -> Loaded? {
        if let d = Self.decode(src) { return d }
        guard !src.isEmpty, !src.hasPrefix("data:"), let load else { return nil }
        if let hit = cache.object(forKey: src as NSString) { return hit.loaded }
        guard let data = try? await load(src), let image = UIImage(data: data) else { return nil }
        let loaded = Loaded(image: image, data: data)
        cache.setObject(Box(loaded), forKey: src as NSString, cost: data.count + Int(image.size.width * image.size.height) * 4)
        return loaded
    }

    /// ``thumbnail(_:side:)``'s, when it was made already.
    func keptThumbnail(_ src: String, side: CGFloat) -> UIImage? { cache.object(forKey: Self.key(src, side))?.loaded.image }

    private static func key(_ src: String, _ side: CGFloat) -> NSString { "\(Int(side)) \(src)" as NSString }

    /// A small copy of the image at `src`, for a square of `side` points at
    /// 3 pixels a point (a file's thumbnail, D419): the picture itself isn't
    /// kept. Nil as ``image(_:)``.
    func thumbnail(_ src: String, side: CGFloat) async -> UIImage? {
        let key = Self.key(src, side)
        if let hit = cache.object(forKey: key) { return hit.loaded.image }
        var full = Self.decode(src)?.image
        if full == nil, !src.isEmpty, !src.hasPrefix("data:"), let load, let data = try? await load(src) { full = UIImage(data: data) }
        guard let full, full.size.width > 0, full.size.height > 0 else { return nil }
        let k = side * 3 / min(full.size.width, full.size.height)
        var small = full // (a small copy is as it is)
        if k < 1 {
            guard let made = await full.byPreparingThumbnail(ofSize: CGSize(width: full.size.width * k, height: full.size.height * k)) else { return nil }
            small = made
        }
        cache.setObject(Box(Loaded(image: small, data: Data())), forKey: key, cost: Int(small.size.width * small.size.height) * 4)
        return small
    }

    /// A `data:` image (≤ 256 KiB, ``DataURL``), decoded without the app.
    public static func decode(_ src: String) -> Loaded? {
        guard let data = DataURL.decode(src), let image = UIImage(data: data) else { return nil }
        return Loaded(image: image, data: data)
    }

    /// Loads `src` through `images` when there is one, else decodes it when
    /// it is a `data:` image.
    static func load(_ src: String, with images: XbinImages?) async -> Loaded? {
        if let images { return await images.image(src) }
        return decode(src)
    }
}

/// The files Quick Look previews: the loaded bytes written to a private
/// temporary directory under a name Quick Look can read
/// (``PreviewFile``), removed once the preview closes.
@MainActor
enum QuickLookFile {
    static var root: URL {
        FileManager.default.temporaryDirectory.appendingPathComponent("xbin-quicklook", isDirectory: true)
    }

    /// Writes `data` for a preview; nil when it can't be written.
    static func write(_ data: Data, name: String?) -> URL? {
        let dir = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        let url = dir.appendingPathComponent(PreviewFile.name(name, data: data))
        do {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try data.write(to: url, options: [.atomic])
            return url
        } catch {
            return nil
        }
    }

    /// Removes a file written by ``write(_:name:)`` (and its directory).
    static func remove(_ url: URL) {
        let dir = url.deletingLastPathComponent()
        guard dir.deletingLastPathComponent().standardizedFileURL == root.standardizedFileURL else { return }
        try? FileManager.default.removeItem(at: dir)
    }
}

/// Opens the image in Quick Look (the system previewer: zoom, share, save,
/// markup) while `url` is set, and removes the temporary file afterwards.
struct QuickLookModifier: ViewModifier {
    @Binding var url: URL?
    /// The files shown since it opened: a better one may take the first's place.
    @State private var shown: [URL] = []

    func body(content: Content) -> some View {
        content
            .quickLookPreview($url)
            .onChange(of: url) { _, new in
                if let new { return shown.append(new) }
                shown.forEach(QuickLookFile.remove)
                shown = []
            }
    }
}

/// An image file of a message: a thumbnail (a placeholder while it loads
/// or when it can't), tapped to open in Quick Look — or, with `onOpen`, as
/// the tile or the app's viewer of all the message's files has it.
struct FileThumbnail: View {
    let file: ChatFile
    var onOpen: (@MainActor () -> Void)?
    @Environment(\.xbinImages) private var images
    @ScaledMetric(relativeTo: .body) private var maxHeight: CGFloat = 150
    @State private var loaded: XbinImages.Loaded?
    @State private var preview: URL?

    var body: some View {
        let src = file.thumbnailSource ?? ""
        Button {
            if let onOpen { onOpen() } else if let loaded { preview = QuickLookFile.write(loaded.data, name: file.name) }
        } label: {
            thumb
        }
        .buttonStyle(.plain)
        .disabled(loaded == nil && onOpen == nil)
        .accessibilityLabel(Text(verbatim: file.name))
        .accessibilityHint(loaded == nil && onOpen == nil ? "" : "Opens a preview")
        .task(id: src) { loaded = await XbinImages.load(src, with: images) }
        .modifier(QuickLookModifier(url: $preview))
    }

    /// The box is the same before the image is there and after
    /// (``PictureBox/thumbnail(w:h:maxHeight:)``): from the size the message
    /// tells (rev 3), which the image then covers; else a grey one, the image
    /// whole in it.
    private var thumb: some View {
        let shape = RoundedRectangle.xbinPlate
        let known = file.width > 0 && file.height > 0
        let size = PictureBox.thumbnail(w: file.width, h: file.height, maxHeight: Double(maxHeight))
        return Rectangle()
            .fill(XbinColor.fill)
            .frame(width: size.width, height: size.height)
            .overlay {
                if let loaded {
                    if known { Image(uiImage: loaded.image).resizable().scaledToFill() } else { Image(uiImage: loaded.image).resizable().scaledToFit() }
                } else {
                    Image(systemName: XbinIcons.UI.image).foregroundStyle(XbinColor.muted)
                }
            }
            .clipShape(shape)
            .overlay { if loaded != nil { shape.strokeBorder(XbinColor.border, lineWidth: 0.5) } }
    }
}

/// A non-image file (or an image without a source): its name in a chip. One
/// that can be opened (`onOpen`) shows what kind it is.
struct FileChip: View {
    let file: ChatFile
    var onOpen: (@MainActor () -> Void)?

    var body: some View {
        if let onOpen {
            Button { onOpen() } label: { chip.contentShape(Rectangle().inset(by: -8)) }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: file.name))
                .accessibilityHint("Opens it")
        } else {
            chip
        }
    }

    private var symbol: String {
        if onOpen != nil { return XbinFileKind(name: file.name, mime: file.mime).symbol }
        return file.isImage ? XbinIcons.UI.image : XbinIcons.UI.attachment
    }

    private var chip: some View {
        Label(file.name, systemImage: symbol)
            .font(.caption)
            .lineLimit(1)
            .truncationMode(.middle)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(XbinColor.fill, in: RoundedRectangle.xbinPlate)
    }
}
#endif
