import Foundation
import Observation
import PhotosUI
import UIKit
import UniformTypeIdentifiers
import VisionKit
import XbinCore
import XbinRenderer

// The system's pickers for a native tile's attach buttons (D419): Photos,
// the camera, the document scanner and Files, over whatever is in front — a
// tile's sheet too, over which SwiftUI presents nothing from the screen
// below. What was picked, pasted or dropped becomes ``PickedFile``s by the
// same rules (AttachPicker's, for the agent's own screen).

/// The controller in front, for what the app presents by itself.
@MainActor
enum FrontController {
    /// Once whatever is leaving has left (a menu, a popover): UIKit presents
    /// nothing from a controller that is on its way out. Nil: no window.
    static func ready() async -> UIViewController? {
        for _ in 0..<80 {
            if let c = now(), !(c is UIAlertController), c.transitionCoordinator == nil { return c }
            try? await Task.sleep(for: .milliseconds(25))
        }
        return nil
    }

    static func now() -> UIViewController? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let window = (scenes.first { $0.activationState == .foregroundActive } ?? scenes.first)?.windows.first(where: \.isKeyWindow),
              var top = window.rootViewController else { return nil }
        while let next = top.presentedViewController {
            if next.isBeingDismissed { return nil }
            top = next
        }
        return top
    }
}

/// One pick at a time: where from (asked when there are several places),
/// the system's own screen, and what was chosen ([]: nothing, or a cancel).
@MainActor
@Observable
final class TilePicker: NSObject {
    /// What was chosen is being read (a large film, many photos).
    private(set) var loading = false
    /// A file that was left out (unreadable, not accepted), said once.
    private(set) var notice: String?

    @ObservationIgnored private var waiting: CheckedContinuation<Chosen, Never>?
    @ObservationIgnored private weak var shown: UIViewController?

    /// (made and read on the main actor alone)
    private enum Chosen: @unchecked Sendable {
        case none
        case items([NSItemProvider])
        case files([URL])
        case photo(UIImage)
        case pages(Data)
    }

    static let hasCamera = UIImagePickerController.isSourceTypeAvailable(.camera)
    static let hasScanner = VNDocumentCameraViewController.isSupported || ScannedPaper.fake

    /// The places of `from` that can give what `accept` allows.
    static func sources(_ from: [AttachSource], accept: String?) -> [AttachSource] {
        AttachSource.available(from, filter: AcceptFilter(accept), camera: hasCamera, scanner: hasScanner)
    }

    func pick(_ from: [AttachSource], accept: String?, multiple: Bool, limits: PickLimits) async -> [PickedFile] {
        guard waiting == nil else { return [] }
        notice = nil
        let filter = AcceptFilter(accept), most = multiple ? 10 : 1
        let places = Self.sources(from, accept: accept)
        guard let front = await FrontController.ready() else { return [] }
        var place: AttachSource? = places[0]
        if places.count > 1 { place = await ask(places, over: front) }
        guard let place, let front = await FrontController.ready() else { return [] }
        let chosen = await withCheckedContinuation { (c: CheckedContinuation<Chosen, Never>) in
            waiting = c
            open(place, filter: filter, most: most, over: front)
        }
        loading = true
        defer { loading = false }
        #if DEBUG
        NSLog("xbin-file picked %@", String(describing: chosen))
        #endif
        switch chosen {
        case .none: return []
        case .items(let items): return await read(Array(items.prefix(most)), filter: filter, limits: limits, pasted: false)
        case .files(let urls): return read(Array(urls.prefix(most)), filter: filter, limits: limits)
        case .photo(let image):
            guard let jpeg = image.jpegData(compressionQuality: 0.85) else { return [] }
            return [PickedImage.file(jpeg, name: "Photo-\(PickedImage.stamp()).jpg", mime: "image/jpeg", limit: limits.image)]
        case .pages(let pdf):
            return [PickedImage.file(pdf, name: "Scan-\(PickedImage.stamp()).pdf", mime: "application/pdf", limit: limits.file)]
        }
    }

    /// What was pasted or dropped into a text, as it had been picked.
    func take(_ items: [NSItemProvider], accept: String?, multiple: Bool, limits: PickLimits) async -> [PickedFile] {
        notice = nil
        loading = true
        defer { loading = false }
        return await read(Array(items.prefix(multiple ? 10 : 1)), filter: AcceptFilter(accept), limits: limits, pasted: true)
    }

    /// The pick is over (the tile's runtime stopped): whoever waits hears
    /// that nothing was chosen.
    func cancel() {
        guard waiting != nil else { return }
        shown?.dismiss(animated: false)
        finish(.none)
    }

    private func finish(_ c: Chosen) {
        let w = waiting
        waiting = nil
        w?.resume(returning: c)
    }

    /// The menu, where the button itself has none (a composer's, a swipe's).
    private func ask(_ places: [AttachSource], over front: UIViewController) async -> AttachSource? {
        await withCheckedContinuation { (c: CheckedContinuation<AttachSource?, Never>) in
            let sheet = UIAlertController(title: nil, message: nil, preferredStyle: .actionSheet)
            for p in places { sheet.addAction(UIAlertAction(title: p.title, style: .default) { _ in c.resume(returning: p) }) }
            sheet.addAction(UIAlertAction(title: "Cancel", style: .cancel) { _ in c.resume(returning: nil) })
            if let pop = sheet.popoverPresentationController {
                pop.sourceView = front.view
                pop.sourceRect = CGRect(x: front.view.bounds.midX, y: front.view.bounds.maxY - 80, width: 1, height: 1)
                pop.permittedArrowDirections = []
            }
            front.present(sheet, animated: true)
        }
    }

    private func open(_ place: AttachSource, filter: AcceptFilter, most: Int, over front: UIViewController) {
        #if DEBUG
        if place == .scan, ScannedPaper.fake { return finish(.pages(ScannedPaper.pdf(pages: 2) { ScannedPaper.fakePage($0) })) }
        #endif
        let c: UIViewController
        switch place {
        case .photos:
            var config = PHPickerConfiguration()
            config.selectionLimit = most
            config.preferredAssetRepresentationMode = .compatible
            config.filter = filter.isAny || (filter.allowsImages && filter.allowsVideos) ? .any(of: [.images, .videos]) : filter.allowsVideos ? .videos : .images
            let p = PHPickerViewController(configuration: config)
            p.delegate = self
            c = p
        case .camera:
            let p = UIImagePickerController()
            p.sourceType = .camera
            p.mediaTypes = [UTType.image.identifier]
            p.delegate = self
            c = p
        case .scan:
            let p = VNDocumentCameraViewController()
            p.delegate = self
            c = p
        case .files:
            let p = UIDocumentPickerViewController(forOpeningContentTypes: Self.types(filter)) // (in place: a file too big is never copied)
            p.allowsMultipleSelection = most > 1
            p.delegate = self
            c = p
        }
        // Never full screen: that takes the screen below off its window, and
        // a native tile that isn't on one stops.
        c.modalPresentationStyle = place == .scan || place == .camera ? .overFullScreen : .pageSheet
        c.presentationController?.delegate = self
        shown = c
        front.present(c, animated: true)
    }

    static func types(_ filter: AcceptFilter) -> [UTType] {
        if filter.isAny { return [.item] }
        let families: [String: UTType] = ["image/*": .image, "video/*": .movie, "audio/*": .audio, "text/*": .text]
        let out = filter.types.compactMap { families[$0] ?? ($0.hasSuffix("/*") ? .item : UTType(mimeType: $0)) }
            + filter.extensions.compactMap { UTType(filenameExtension: $0) }
        return out.isEmpty ? [.item] : out
    }

    // MARK: reading

    private func read(_ urls: [URL], filter: AcceptFilter, limits: PickLimits) -> [PickedFile] {
        urls.compactMap { url in
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let name = TileResource.fileName(url.lastPathComponent, fallback: "file")
            let type = UTType(filenameExtension: url.pathExtension)
            guard filter.accepts(name: name, mime: type?.preferredMIMEType ?? "") else {
                notice = "\(name) isn't a kind of file this accepts"
                return nil
            }
            guard let f = PickedImage.read(url, name: name, type: type, limits: limits) else {
                notice = "\(name) couldn't be read"
                return nil
            }
            return f
        }
    }

    /// `pasted`: named as the item says; from Photos, by the moment.
    private func read(_ items: [NSItemProvider], filter: AcceptFilter, limits: PickLimits, pasted: Bool) async -> [PickedFile] {
        let stamp = PickedImage.stamp()
        var out: [PickedFile] = []
        for (i, item) in items.enumerated() {
            guard let id = Self.fileType(item, pasted: pasted) else { continue }
            let type = UTType(id) ?? .data
            let picture = type.conforms(to: .image)
            var name = (pasted ? item.suggestedName : nil) ?? "\(pasted ? "Pasted" : picture ? "Photo" : "Video")-\(stamp)-\(i + 1)"
            if let ext = type.preferredFilenameExtension, (name as NSString).pathExtension.lowercased() != ext, UTType(filenameExtension: (name as NSString).pathExtension) != type {
                name += "." + ext
            }
            #if DEBUG
            NSLog("xbin-file reading %@ of %@", id, item.registeredTypeIdentifiers.joined(separator: " "))
            #endif
            let f = await PickedImage.read(item, type: id, name: TileResource.fileName(name, fallback: "file"), limits: limits)
            #if DEBUG
            NSLog("xbin-file read %@ %ld", f?.name ?? "nothing", f?.bytes ?? 0)
            #endif
            guard let f else { notice = "\(name) couldn't be read"; continue }
            guard filter.accepts(name: f.name, mime: f.mime) else { notice = "\(f.name) isn't a kind of file this accepts"; continue }
            out.append(f)
        }
        return out
    }

    private static func fileType(_ item: NSItemProvider, pasted: Bool) -> String? {
        let types = item.registeredTypeIdentifiers
        if !pasted {
            return types.first { UTType($0)?.conforms(to: .image) == true } ?? types.first { UTType($0)?.conforms(to: .movie) == true } ?? types.first
        }
        return PastedItem.fileType(types) { a, b in
            guard let a = UTType(a), let b = UTType(b) else { return a == b }
            return a.conforms(to: b)
        }
    }
}

extension TilePicker: PHPickerViewControllerDelegate, UIDocumentPickerDelegate, UIImagePickerControllerDelegate, UINavigationControllerDelegate,
    @preconcurrency VNDocumentCameraViewControllerDelegate, UIAdaptivePresentationControllerDelegate {
    private func leave(_ c: UIViewController, _ chosen: Chosen) {
        c.dismiss(animated: true)
        finish(chosen)
    }

    func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
        leave(picker, results.isEmpty ? .none : .items(results.map(\.itemProvider)))
    }

    // (the document picker goes by itself)
    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) { finish(.files(urls)) }
    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) { finish(.none) }

    func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
        leave(picker, (info[.originalImage] as? UIImage).map(Chosen.photo) ?? .none)
    }
    func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { leave(picker, .none) }

    func documentCameraViewController(_ controller: VNDocumentCameraViewController, didFinishWith scan: VNDocumentCameraScan) {
        leave(controller, scan.pageCount > 0 ? .pages(ScannedPaper.pdf(pages: scan.pageCount) { scan.imageOfPage(at: $0) }) : .none)
    }
    func documentCameraViewControllerDidCancel(_ controller: VNDocumentCameraViewController) { leave(controller, .none) }
    func documentCameraViewController(_ controller: VNDocumentCameraViewController, didFailWithError error: any Error) {
        notice = "The scanner didn't start"
        leave(controller, .none)
    }

    /// Swiped away.
    func presentationControllerDidDismiss(_ presentationController: UIPresentationController) { finish(.none) }
}

/// Pages from the document scanner as one PDF: each as wide as A4, as tall as
/// it is, its picture as JPEG.
@MainActor
enum ScannedPaper {
    /// Debug builds' `-XbinFakeScan YES` (the UI tests: a simulator has no
    /// camera): two pages come from the scanner at once.
    #if DEBUG
    static let fake = UserDefaults.standard.bool(forKey: "XbinFakeScan")
    static func fakePage(_ i: Int) -> UIImage {
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: 1240, height: i == 0 ? 1754 : 1240), format: f).image { c in
            UIColor(red: i == 0 ? 0.95 : 0.75, green: 0.9, blue: 0.7, alpha: 1).setFill()
            c.fill(CGRect(x: 0, y: 0, width: 1240, height: 1754))
        }
    }
    #else
    static let fake = false
    #endif

    static func pdf(pages: Int, image: (Int) -> UIImage) -> Data {
        UIGraphicsPDFRenderer(bounds: CGRect(x: 0, y: 0, width: 595, height: 842)).pdfData { ctx in
            for i in 0..<pages {
                autoreleasepool {
                    let picture = image(i)
                    guard picture.size.width > 0 else { return }
                    let page = CGRect(x: 0, y: 0, width: 595, height: 595 * picture.size.height / picture.size.width)
                    ctx.beginPage(withBounds: page, pageInfo: [:])
                    // (drawn from JPEG bytes, the PDF keeps them instead of every pixel)
                    (picture.jpegData(compressionQuality: 0.7).flatMap(UIImage.init(data:)) ?? picture).draw(in: page)
                }
            }
        }
    }
}

/// The bytes of a chosen file, by the rules every attach follows: a picture
/// that isn't a JPEG, a PNG or a GIF becomes a JPEG; one over the limit is
/// named and measured, never read whole.
enum PickedImage {
    static func stamp() -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyyMMdd-HHmmss"
        return f.string(from: Date())
    }

    static func file(_ data: Data, name: String, mime: String, limit: Int) -> PickedFile {
        data.count <= limit ? PickedFile(name: name, mime: mime, data: data) : .unread(name: name, mime: mime, bytes: data.count)
    }

    static func read(_ url: URL, name: String, type: UTType?, limits: PickLimits) -> PickedFile? {
        let picture = type?.conforms(to: .image) ?? false
        let mime = type?.preferredMIMEType ?? ""
        let size = (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
        guard limits.reads(size, image: picture) else { return .unread(name: name, mime: mime, bytes: size) }
        guard let data = try? Data(contentsOf: url) else { return nil }
        return file(data, name: name, mime: mime, limit: limits.limit(image: picture))
    }

    /// An item's bytes (Photos, a paste, a drop), a picture made one every
    /// backend reads.
    @MainActor static func read(_ item: NSItemProvider, type id: String, name: String, limits: PickLimits) async -> PickedFile? {
        let type = UTType(id) ?? .data
        let got: PickedFile? = await withCheckedContinuation { c in
            item.loadFileRepresentation(forTypeIdentifier: id) { url, _ in
                c.resume(returning: url.flatMap { read($0, name: name, type: type, limits: limits) }) // (the file goes when this returns)
            }
        }
        guard let got, got.oversize == nil, type.conforms(to: .image), !type.conforms(to: .jpeg), !type.conforms(to: .png), !type.conforms(to: .gif),
              !type.conforms(to: .svg) else { return got }
        guard let jpeg = UIImage(data: got.data)?.jpegData(compressionQuality: 0.85) else { return nil }
        return file(jpeg, name: (name as NSString).deletingPathExtension + ".jpg", mime: "image/jpeg", limit: limits.image)
    }
}
