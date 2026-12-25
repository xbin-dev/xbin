import Foundation
import Observation
import QuickLook
import UIKit
import XbinCore
import XbinRenderer

/// Files of a tile's in the system's viewer (Quick Look), at one of them, the
/// others a swipe away (D419: `files`, a message's file, `native.preview`).
/// Each is fetched when its page is shown (``TileFileLoader``: the tile's own
/// paths, its frame token, at most 200 MB, to disk) and removed with the
/// viewer. Markup is shown as its text (``FilePreviewPlan``): Quick Look
/// would run a page's scripts and load what it links to. A link in a document
/// leaves the app only for a tile that may open links (cap:open-links).
@MainActor
final class TileFilePreview: NSObject {
    static func show(files: [XbinFileRef], index: Int, runtime: NativeTileRuntime) {
        guard !files.isEmpty else { return }
        let viewer = TileFilePreview(files, at: min(files.count - 1, max(0, index)), loader: runtime.hatches.files, canOpenLinks: runtime.tile.canOpenLinks)
        Task {
            guard let front = await FrontController.ready(), !(front is QLPreviewController) else { return }
            shown = viewer // (Quick Look holds its data source weakly)
            front.present(viewer.controller, animated: true)
        }
    }

    private static var shown: TileFilePreview?

    private enum State {
        case none, loading(Double), there(TileFileLoader.Got), failed(String)
        /// Here, but nothing the viewer shows.
        case strange(TileFileLoader.Got)
    }

    /// A page: Quick Look asks for its file's address and its title.
    private final class Page: NSObject, QLPreviewItem {
        let ref: XbinFileRef
        var state = State.none
        var file: URL?
        init(_ ref: XbinFileRef) { self.ref = ref }
        var previewItemURL: URL? { file }
        var previewItemTitle: String? { if case .there(let g) = state { return g.name } else { return ref.name } }
    }

    private let controller: Viewer
    private let loader: TileFileLoader
    private let canOpenLinks: Bool
    private let pages: [Page]
    private let cover = PreviewCover()
    private var turning: NSKeyValueObservation?
    /// The page in front.
    private var at: Int
    private var loads: [Int: Task<Void, Never>] = [:]

    private init(_ files: [XbinFileRef], at index: Int, loader: TileFileLoader, canOpenLinks: Bool) {
        self.loader = loader
        self.canOpenLinks = canOpenLinks
        pages = files.map(Page.init)
        at = index
        controller = Viewer(cover: cover)
        super.init()
        controller.dataSource = self
        controller.delegate = self
        controller.currentPreviewItemIndex = index
        cover.again = { [weak self] in self?.again() }
        cover.share = { [weak self] in self?.share() }
        turning = controller.observe(\.currentPreviewItemIndex, options: [.new]) { [weak self] _, _ in
            Task { @MainActor in self?.turned() }
        }
        turned()
    }

    /// A page is in front: its file comes now, if it isn't here. (Quick Look
    /// says no page at all until it shows one.)
    private func turned() {
        let now = controller.currentPreviewItemIndex
        #if DEBUG
        NSLog("xbin-file viewer at %ld (was %ld) %@", now, at, String(describing: pages.indices.contains(now) ? pages[now].state : .none))
        #endif
        if pages.indices.contains(now) { at = now }
        if case .none = pages[at].state { load(at) }
        draw()
    }

    private func load(_ i: Int) {
        let page = pages[i]
        page.state = .loading(0)
        loads[i] = Task { [weak self, loader] in
            do {
                let got = try await loader.fetch(page.ref) { [weak self] part in
                    guard case .loading = page.state else { return }
                    page.state = .loading(part)
                    self?.draw()
                }
                guard let self, !Task.isCancelled else { return TileFilesFolder.remove(got.url) }
                self.came(got, i)
            } catch {
                guard !Task.isCancelled else { return }
                page.state = .failed((error as? TileFileProblem)?.words ?? "The file didn't come")
                self?.draw()
            }
        }
    }

    private func came(_ got: TileFileLoader.Got, _ i: Int) {
        let page = pages[i]
        let folder = got.url.deletingLastPathComponent()
        let head = (try? FileHandle(forReadingFrom: got.url)).flatMap { h in defer { try? h.close() }; return try? h.read(upToCount: 512) } ?? Data()
        let plan = FilePreviewPlan.of(name: got.name, mime: got.mime, head: head)
        var file: URL?
        switch plan {
        case .shareOnly: break
        case .show(let name):
            // (a folder of its own: the file as it is keeps its own name, which Share takes)
            file = name == got.name ? got.url : Self.copy(got.url, to: folder.appendingPathComponent("view"), name) { try FileManager.default.copyItem(at: got.url, to: $0) }
        case .text(let name):
            file = Self.copy(got.url, to: folder.appendingPathComponent("view"), name) { to in
                if got.bytes > 8 << 20 { return try FileManager.default.copyItem(at: got.url, to: to) }
                try FilePreviewPlan.text(Data(contentsOf: got.url)).write(to: to)
            }
        }
        if let file, QLPreviewController.canPreview(file as NSURL) {
            page.state = .there(got)
            page.file = file
        } else {
            page.state = .strange(got)
            page.file = got.url // (its own page for such a file lies under the cover)
        }
        #if DEBUG
        NSLog("xbin-file viewer %ld came: %@ %@", i, String(describing: plan), String(describing: page.state))
        #endif
        if i == at { controller.refreshCurrentPreviewItem() }
        draw()
    }

    private static func copy(_ from: URL, to folder: URL, _ name: String, _ write: (URL) throws -> Void) -> URL? {
        let to = folder.appendingPathComponent(name)
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try write(to)
            return to
        } catch { return nil }
    }

    /// The cover says what Quick Look can't: on its way, failed, not shown.
    private func draw() {
        let page = pages[at]
        switch page.state {
        case .none: cover.show(.loading(page.ref.name, 0))
        case .loading(let part): cover.show(.loading(page.ref.name, part))
        case .there: cover.show(nil)
        case .failed(let why): cover.show(.failed(page.ref.name, why))
        case .strange(let got): cover.show(.strange(got.name, [XbinFileKind(name: got.name, mime: got.mime).word, XbinFileWords.size(Double(got.bytes))].filter { !$0.isEmpty }))
        }
    }

    private func again() {
        guard case .failed = pages[at].state else { return }
        load(at)
        draw()
    }

    private func share() {
        guard case .strange(let got) = pages[at].state else { return }
        let c = UIActivityViewController(activityItems: [got.url], applicationActivities: nil)
        TileFileActions.middle(c, of: controller)
        controller.present(c, animated: true)
    }

    private func over() {
        turning = nil
        loads.values.forEach { $0.cancel() }
        for p in pages {
            switch p.state { case .there(let g), .strange(let g): TileFilesFolder.remove(g.url); default: break }
        }
        if Self.shown === self { Self.shown = nil }
    }
}

extension TileFilePreview: QLPreviewControllerDataSource, @preconcurrency QLPreviewControllerDelegate {
    func numberOfPreviewItems(in controller: QLPreviewController) -> Int { pages.count }
    func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> any QLPreviewItem { pages[index] }
    func previewControllerDidDismiss(_ controller: QLPreviewController) { over() }
    func previewController(_ controller: QLPreviewController, shouldOpen url: URL, for item: any QLPreviewItem) -> Bool { canOpenLinks }
}

/// Quick Look with our cover kept over whatever it puts in its view.
private final class Viewer: QLPreviewController {
    private let cover: PreviewCover

    init(cover: PreviewCover) {
        self.cover = cover
        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        cover.place(in: view)
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        view.bringSubviewToFront(cover)
        #if DEBUG
        NSLog("xbin-file viewer views %@ cover hidden %@", view.subviews.map { String(describing: type(of: $0)) }.joined(separator: " "), String(cover.isHidden))
        #endif
    }
}

/// What lies over a page of the viewer while its file isn't shown: how far it
/// is, why it didn't come, or what it is. Touches go through it but for its
/// button, so a swipe still turns the page.
private final class PreviewCover: UIView {
    enum Words { case loading(String, Double), failed(String, String), strange(String, [String]) }

    var again: (@MainActor () -> Void)?
    var share: (@MainActor () -> Void)?
    private let inside = UIContentUnavailableView(configuration: .empty())

    init() {
        super.init(frame: .zero)
        backgroundColor = XbinColor.uiShade(XbinPalette.bg)
        fill(self, with: inside)
        accessibilityIdentifier = "file-cover"
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    /// Over the page, under the viewer's own bars.
    func place(in view: UIView) {
        translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(self)
        NSLayoutConstraint.activate([
            topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor), bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor),
            leadingAnchor.constraint(equalTo: view.leadingAnchor), trailingAnchor.constraint(equalTo: view.trailingAnchor),
        ])
    }

    private func fill(_ outer: UIView, with v: UIView) {
        v.translatesAutoresizingMaskIntoConstraints = false
        outer.addSubview(v)
        NSLayoutConstraint.activate([
            v.topAnchor.constraint(equalTo: outer.topAnchor), v.bottomAnchor.constraint(equalTo: outer.bottomAnchor),
            v.leadingAnchor.constraint(equalTo: outer.leadingAnchor), v.trailingAnchor.constraint(equalTo: outer.trailingAnchor),
        ])
    }

    func show(_ w: Words?) {
        isHidden = w == nil
        guard let w else { return }
        superview?.bringSubviewToFront(self)
        var c: UIContentUnavailableConfiguration
        switch w {
        case .loading(let file, let part):
            c = .loading()
            c.text = file
            c.secondaryText = part > 0 ? XbinKit.percent(part) : nil
        case .failed(let file, let why):
            c = .empty()
            c.image = UIImage(systemName: "exclamationmark.triangle")
            c.text = file
            c.secondaryText = why
            offer("Try again", again, &c)
        case .strange(let file, let facts):
            c = .empty()
            c.image = UIImage(systemName: XbinFileKind(name: file, mime: nil).symbol)
            c.text = file
            c.secondaryText = facts.joined(separator: ", ")
            offer("Share", share, &c)
        }
        inside.configuration = c
    }

    private func offer(_ title: String, _ act: (@MainActor () -> Void)?, _ c: inout UIContentUnavailableConfiguration) {
        c.button = .filled()
        c.button.title = title
        c.buttonProperties.primaryAction = UIAction { _ in act?() }
    }

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        let hit = super.hitTest(point, with: event)
        return hit is UIControl ? hit : nil
    }
}
