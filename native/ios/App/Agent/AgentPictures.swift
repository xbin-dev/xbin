import SwiftUI
import UIKit
import XbinAgent
import XbinRenderer
#if canImport(ImageIO)
import ImageIO
#endif

// Drawing the pictures an agent read (D398). A session of screenshots is
// megabytes each, so a picture is never decoded at its own size for a small
// box: ImageIO reads it straight to the pixels it is drawn at, off the main
// thread, two at a time, and only what a transcript's or a gallery's small
// boxes show is kept, in a cache of 32 MB. A large box lets its pixels go
// when it leaves the screen.
//
// Where the bytes are not here (D416), a box asks XbinAgent's PictureLoader
// for a copy as wide as it draws the picture, when it comes near the view (a
// lazy list makes it then) and until it leaves it. The box is the caller's,
// made from the picture's own size; the picture lies in it and never gives it one.

extension PictureProblem {
    /// Why, in words (the web's, where it has them).
    var words: String {
        switch self {
        case .gone: return MediaWords.goneVersion
        case .bad: return MediaWords.bad
        case .noCopy: return "" // (the box keeps its plate: opened large it is read)
        case .unreached: return "The picture did not load"
        }
    }

    var glyph: String { self == .noCopy ? "photo" : "exclamationmark.triangle" }
}

final class PictureDecoder: @unchecked Sendable {
    static let shared = PictureDecoder()

    /// The longest side the large view decodes: 4096 px, 64 MB at most.
    static let largest = 4096
    /// Past this many pixels a picture is refused before it is decoded (a
    /// few KB can name a size that would take gigabytes).
    static let maxPixels = 64_000_000

    private let queue: OperationQueue = {
        let q = OperationQueue()
        q.name = "dev.xbin.pictures"
        q.maxConcurrentOperationCount = 2
        q.qualityOfService = .userInitiated
        return q
    }()
    private let cache: NSCache<NSString, UIImage> = {
        let c = NSCache<NSString, UIImage>()
        c.totalCostLimit = 32 << 20
        return c
    }()

    private static func key(_ b: PictureBytes, _ side: Int) -> NSString { "\(b.name)@\(side)" as NSString }

    /// One decoded before at this size, still kept.
    func kept(_ bytes: PictureBytes, side: Int) -> UIImage? { cache.object(forKey: Self.key(bytes, side)) }

    /// The picture with its longest side at most `side` pixels (never
    /// enlarged), turned as it says; `keep`: in the cache for the next box.
    func image(_ bytes: PictureBytes, side: Int, keep: Bool) async throws -> UIImage {
        if let hit = kept(bytes, side: side) { return hit }
        let op = Decode(bytes, side: min(side, Self.largest))
        let out: UIImage = try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { c in
                op.done = { c.resume(with: $0) }
                queue.addOperation(op)
            }
        } onCancel: { op.cancel() } // scrolled away before its turn: never decoded
        if keep, let cg = out.cgImage { cache.setObject(out, forKey: Self.key(bytes, side), cost: cg.bytesPerRow * cg.height) }
        return out
    }

    private final class Decode: Operation, @unchecked Sendable {
        let source: PictureBytes
        let side: Int
        var done: ((Result<UIImage, any Error>) -> Void)?

        init(_ source: PictureBytes, side: Int) {
            self.source = source
            self.side = side
        }

        // (main runs for a cancelled one too: start() is overridden so its waiter is always answered)
        override func start() {
            let r: Result<UIImage, any Error> = isCancelled ? .failure(CancellationError()) : Result { try PictureDecoder.decode(source, side: side) }
            done?(r)
            done = nil
            super.start()
        }

        override func main() {}
    }

    private static func decode(_ source: PictureBytes, side: Int) throws -> UIImage {
        guard let data = source.data() else { throw PictureProblem.gone }
        #if canImport(ImageIO)
        // its type by its bytes again: whatever holds the bytes, only these four are ever handed to a decoder
        guard PictureHead(data) != nil, let src = CGImageSourceCreateWithData(data as CFData, [kCGImageSourceShouldCache: false] as CFDictionary),
              let props = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any],
              let w = props[kCGImagePropertyPixelWidth] as? Int, let h = props[kCGImagePropertyPixelHeight] as? Int,
              w > 0, h > 0, w.multipliedReportingOverflow(by: h).overflow == false, w * h <= maxPixels else { throw PictureProblem.bad }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true, kCGImageSourceThumbnailMaxPixelSize: min(side, max(w, h)),
        ]
        guard let cg = CGImageSourceCreateThumbnailAtIndex(src, 0, options as CFDictionary) else { throw PictureProblem.bad }
        return UIImage(cgImage: cg)
        #else
        guard let i = UIImage(data: data) else { throw PictureProblem.bad }
        return i
        #endif
    }
}

/// A picture in a box: a grey plate until its pixels are there, its
/// problem's words (a glyph in a small box) when it can't be drawn. It takes
/// the box it is given, whatever the picture's shape turns out to be.
struct PictureView: View {
    let image: ToolImage
    let from: PictureLoader
    /// It covers the box (a thumbnail); else it lies whole in it.
    var fill = false
    /// A row's thumbnail: kept, and its problem is only a glyph.
    var small = false

    @State private var box = CGSize.zero
    @State private var drawn: (name: String, image: UIImage)?
    @State private var problem: PictureProblem?
    @Environment(\.displayScale) private var scale

    var body: some View {
        let need = box.width > 0 && box.height > 0
            ? PictureLoader.need(image, box: (Double(box.width), Double(box.height)), fill: fill, scale: Double(scale)) : nil
        let pixels = drawn?.name == image.name ? drawn?.image : need.flatMap { n in // (here already: drawn with its box)
            from.kept(image, width: n.copy).flatMap { PictureDecoder.shared.kept($0, side: n.side) }
        }
        Color.clear
            .overlay {
                if let pixels {
                    if fill { Image(uiImage: pixels).resizable().scaledToFill() } else { Image(uiImage: pixels).resizable().scaledToFit() }
                } else {
                    Rectangle().fill(XbinColor.fill).overlay { if let problem { said(problem) } }
                }
            }
            .onGeometryChange(for: CGSize.self) { $0.size } action: { box = $0 }
            .task(id: need.map { "\(image.name)@\($0.copy)@\($0.side)" } ?? "") {
                guard let need else { return }
                problem = nil
                do {
                    let bytes = try await from.copy(image, width: need.copy)
                    drawn = (image.name, try await PictureDecoder.shared.image(bytes, side: need.side, keep: true))
                } catch let p as PictureProblem {
                    problem = p
                } catch {}
            }
            .onDisappear { if !small { drawn = nil } } // (the cache has it, while there is room)
            .accessibilityHidden(true)
    }

    @ViewBuilder private func said(_ p: PictureProblem) -> some View {
        if small || p.words.isEmpty {
            Image(systemName: p.glyph).font(small ? .caption : .body).foregroundStyle(XbinColor.muted)
        } else {
            Text(verbatim: p.words).font(.footnote).foregroundStyle(XbinColor.muted)
                .multilineTextAlignment(.center).padding(8)
        }
    }
}

/// One picture, zoomed and moved by hand: a pinch, a double tap (fit and
/// actual size), a drag; fitted, a swipe turns to the next (`turn`: +1 the
/// older, −1 the newer). Its content is the picture at its own size in
/// points, however few pixels were decoded for it.
struct ZoomPicture: UIViewRepresentable {
    let image: UIImage
    /// The picture's own size.
    let size: CGSize
    @Binding var actual: Bool
    let label: String
    let turn: @MainActor (Int) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> PictureScroll {
        let v = PictureScroll(frame: .zero)
        let c = context.coordinator
        v.delegate = c
        c.scroll = v
        let twice = UITapGestureRecognizer(target: c, action: #selector(Coordinator.twice(_:)))
        twice.numberOfTapsRequired = 2
        v.addGestureRecognizer(twice)
        for (d, s) in [(UISwipeGestureRecognizer.Direction.left, #selector(Coordinator.left)), (.right, #selector(Coordinator.right))] {
            let g = UISwipeGestureRecognizer(target: c, action: s)
            g.direction = d
            g.delegate = c
            v.addGestureRecognizer(g)
        }
        return v
    }

    func updateUIView(_ v: PictureScroll, context: Context) {
        context.coordinator.view = self
        v.show(image, size: size, label: label)
        v.set(actual: actual)
    }

    @MainActor
    final class Coordinator: NSObject, UIScrollViewDelegate, UIGestureRecognizerDelegate {
        var view: ZoomPicture
        weak var scroll: PictureScroll?

        init(_ v: ZoomPicture) { view = v }

        func viewForZooming(in scrollView: UIScrollView) -> UIView? { scroll?.picture }

        func scrollViewDidZoom(_ scrollView: UIScrollView) { scroll?.center() }

        func scrollViewDidEndZooming(_ scrollView: UIScrollView, with view: UIView?, atScale scale: CGFloat) {
            guard let s = scroll else { return }
            self.view.actual = !s.fitted
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }

        @objc func twice(_ g: UITapGestureRecognizer) { view.actual.toggle() }
        @objc func left() { if scroll?.fitted == true { view.turn(1) } }
        @objc func right() { if scroll?.fitted == true { view.turn(-1) } }
    }
}

final class PictureScroll: UIScrollView {
    let picture = UIImageView(frame: .zero)
    private var size: CGSize = .zero
    private var laid: CGSize = .zero
    private var wantsActual = false

    override init(frame: CGRect) {
        super.init(frame: frame)
        addSubview(picture)
        picture.isAccessibilityElement = true
        picture.accessibilityTraits = .image
        picture.accessibilityIdentifier = "media-large-picture"
        showsVerticalScrollIndicator = false
        showsHorizontalScrollIndicator = false
        contentInsetAdjustmentBehavior = .never
        bouncesZoom = true
    }

    required init?(coder: NSCoder) { nil }

    /// Its actual size — a small picture, whole at that size already: three times it.
    private var large: CGFloat { minimumZoomScale < 0.98 ? 1 : 3 }

    /// At its whole-picture size.
    var fitted: Bool { zoomScale <= minimumZoomScale * 1.01 }

    func show(_ image: UIImage, size new: CGSize, label: String) {
        picture.accessibilityLabel = label
        guard picture.image !== image || size != new else { return }
        picture.image = image
        guard size != new else { return }
        size = new
        minimumZoomScale = 1
        maximumZoomScale = 1
        zoomScale = 1
        picture.frame = CGRect(origin: .zero, size: new)
        contentSize = new
        laid = .zero
        setNeedsLayout()
    }

    func set(actual: Bool) {
        guard actual != wantsActual else { return }
        wantsActual = actual
        // (a pinch said so itself: it is already there)
        if actual == fitted { setZoomScale(actual ? large : minimumZoomScale, animated: true) }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if bounds.size != laid, size.width > 0, size.height > 0, bounds.width > 0, bounds.height > 0 {
            let was = laid == .zero || fitted
            laid = bounds.size
            minimumZoomScale = min(1, bounds.width / size.width, bounds.height / size.height)
            maximumZoomScale = max(4, minimumZoomScale * 4)
            zoomScale = was && !wantsActual ? minimumZoomScale : min(maximumZoomScale, max(zoomScale, minimumZoomScale))
        }
        center()
    }

    /// Smaller than the view, it lies in the middle.
    func center() {
        let x = max(0, (bounds.width - contentSize.width) / 2), y = max(0, (bounds.height - contentSize.height) / 2)
        let at = UIEdgeInsets(top: y, left: x, bottom: y, right: x)
        if contentInset != at { contentInset = at }
    }
}

#if DEBUG && canImport(Darwin)
/// The app's memory as iOS counts it (`phys_footprint`), in MB: what the
/// media test measures.
enum MemoryProbe {
    static var on: Bool { UserDefaults.standard.bool(forKey: "XbinMediaMemory") }
    /// The most it was since a probe was first on screen.
    @MainActor static var peak = 0
    static var footprint: Int {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<natural_t>.size)
        let r = withUnsafeMutablePointer(to: &info) { p in
            p.withMemoryRebound(to: integer_t.self, capacity: Int(count)) { task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count) }
        }
        return r == KERN_SUCCESS ? Int(info.phys_footprint >> 20) : -1
    }
}

/// Reads it once a second, under `-XbinMediaMemory YES`.
struct MemoryProbeView: View {
    @State private var now = 0
    var body: some View {
        Color.clear.frame(width: 1, height: 1)
            .accessibilityElement()
            .accessibilityIdentifier("media-memory")
            .accessibilityLabel(Text(verbatim: "\(now) \(MemoryProbe.peak)"))
            .task {
                while !Task.isCancelled {
                    now = MemoryProbe.footprint
                    MemoryProbe.peak = max(MemoryProbe.peak, now)
                    try? await Task.sleep(for: .milliseconds(100))
                }
            }
    }
}
#endif
