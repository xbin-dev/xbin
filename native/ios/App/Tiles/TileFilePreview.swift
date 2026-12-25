import Foundation
import UIKit
import XbinCore
import XbinRenderer

/// Files of a tile's over the tile, at one of them, the others a swipe away
/// (D419: `files`, a message's file, `native.preview`). The pages, the bar and
/// everything said about a file are the app's own, and what draws a file has a
/// page once the file is here (``FileLooks``). Quick Look had them all at
/// first: it draws in a process of its own and now and then never says that a
/// page was turned, and that page stayed blank but for a name.
/// Each file is fetched when its page is shown (``TileFileLoader``: the tile's
/// own paths, its frame token, at most 200 MB, to disk) and removed with the
/// viewer. Markup is shown as its text (``FilePreviewPlan``). A link in a document
/// leaves the app only for a tile that may open links (cap:open-links).
@MainActor
enum TileFilePreview {
    static func show(files: [XbinFileRef], index: Int, runtime: NativeTileRuntime) {
        guard !files.isEmpty else { return }
        let viewer = FileViewer(files, at: min(files.count - 1, max(0, index)), loader: runtime.hatches.files, canOpenLinks: runtime.tile.canOpenLinks)
        Task {
            guard let front = await FrontController.ready(), !(front is FileViewerFrame) else { return }
            let frame = FileViewerFrame(rootViewController: viewer)
            frame.isToolbarHidden = false
            // (never .fullScreen: that takes the tile's screen away, and the tile stops)
            frame.modalPresentationStyle = front.traitCollection.horizontalSizeClass == .regular ? .overFullScreen : .pageSheet
            front.present(frame, animated: true)
        }
    }
}

/// The viewer's bar, and how it is known in front.
private final class FileViewerFrame: UINavigationController {}

/// The pages, one a file.
private final class FileViewer: UIPageViewController, UIPageViewControllerDataSource, UIPageViewControllerDelegate {
    private let pages: [FilePage]
    /// The page in front.
    private var at: Int
    private var turning = false
    private lazy var shareItem = UIBarButtonItem(systemItem: .action, primaryAction: UIAction { [weak self] _ in self?.share() })
    private lazy var earlier = arrow("chevron.backward", "Previous", -1)
    private lazy var later = arrow("chevron.forward", "Next", 1)

    init(_ files: [XbinFileRef], at index: Int, loader: TileFileLoader, canOpenLinks: Bool) {
        pages = files.map { FilePage($0, loader: loader, canOpenLinks: canOpenLinks) }
        at = index
        super.init(transitionStyle: .scroll, navigationOrientation: .horizontal, options: [.interPageSpacing: 20])
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = XbinColor.uiShade(XbinPalette.bg)
        if pages.count > 1 { dataSource = self } // (one file: nothing to turn to)
        delegate = self
        let close = UIBarButtonItem(systemItem: .close, primaryAction: UIAction { [weak self] _ in self?.dismiss(animated: true) })
        close.accessibilityLabel = "Close"
        navigationItem.leftBarButtonItem = close
        for p in pages {
            p.changed = { [weak self, weak p] in if let self, let p, p === pages[at] { bar() } }
            p.share = { [weak self] in self?.share() }
        }
        let room = UIBarButtonItem(systemItem: .flexibleSpace)
        toolbarItems = pages.count > 1 ? [earlier, later, room, shareItem] : [room, shareItem]
        setViewControllers([pages[at]], direction: .forward, animated: false)
        turned()
    }

    private func arrow(_ symbol: String, _ name: String, _ by: Int) -> UIBarButtonItem {
        let b = UIBarButtonItem(image: UIImage(systemName: symbol), primaryAction: UIAction { [weak self] _ in self?.turn(by) })
        b.accessibilityLabel = name
        return b
    }

    /// A page on or back, by the bar (a swipe does the same; not over a page of Quick Look's, which keeps it).
    private func turn(_ by: Int) {
        guard !turning, pages.indices.contains(at + by) else { return }
        at += by
        turning = true
        setViewControllers([pages[at]], direction: by > 0 ? .forward : .reverse, animated: true) { [weak self] _ in self?.turning = false }
        turned()
    }

    /// A page is in front: its file comes now, if it isn't here.
    private func turned() {
        pages[at].wanted()
        bar()
    }

    /// The file's real name, which of how many it is, Share once it is here.
    private func bar() {
        navigationItem.title = pages[at].name
        navigationItem.subtitle = pages.count > 1 ? "\(at + 1) of \(pages.count)" : nil
        shareItem.isEnabled = pages[at].got != nil
        earlier.isEnabled = at > 0
        later.isEnabled = at < pages.count - 1
    }

    private func share() {
        guard let got = pages[at].got else { return }
        let c = UIActivityViewController(activityItems: [got.url], applicationActivities: nil)
        TileFileActions.middle(c, of: self)
        present(c, animated: true)
    }

    private func page(_ by: Int, from c: UIViewController) -> UIViewController? {
        guard let i = pages.firstIndex(where: { $0 === c }), pages.indices.contains(i + by) else { return nil }
        return pages[i + by]
    }

    func pageViewController(_ c: UIPageViewController, viewControllerBefore viewController: UIViewController) -> UIViewController? { page(-1, from: viewController) }
    func pageViewController(_ c: UIPageViewController, viewControllerAfter viewController: UIViewController) -> UIViewController? { page(1, from: viewController) }

    func pageViewController(_ c: UIPageViewController, didFinishAnimating finished: Bool, previousViewControllers: [UIViewController], transitionCompleted completed: Bool) {
        guard completed, let front = viewControllers?.first, let i = pages.firstIndex(where: { $0 === front }) else { return }
        at = i
        turned()
    }

    /// Closed, by its button or pulled down: what is on its way stops, what came goes.
    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        if navigationController?.isBeingDismissed == true { for p in pages { p.over() } }
    }
}

/// A file's page: how far it is, why it didn't come, what it is — or, once it
/// is here and its kind can be drawn, the file.
private final class FilePage: UIViewController {
    private enum State {
        case none, loading(Double), there(TileFileLoader.Got), failed(String)
        /// Here, but nothing the viewer shows.
        case strange(TileFileLoader.Got)
    }

    var changed: (@MainActor () -> Void)?
    var share: (@MainActor () -> Void)?
    private let ref: XbinFileRef
    private let loader: TileFileLoader
    private let canOpenLinks: Bool
    private var state = State.none
    private var load: Task<Void, Never>?
    private let words = UIContentUnavailableView(configuration: .empty())
    private var look: UIViewController?
    /// What draws it has drawn it.
    private var seen = false

    init(_ ref: XbinFileRef, loader: TileFileLoader, canOpenLinks: Bool) {
        (self.ref, self.loader, self.canOpenLinks) = (ref, loader, canOpenLinks)
        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    /// The file, once it is here.
    var got: TileFileLoader.Got? {
        switch state { case .there(let g), .strange(let g): return g; default: return nil }
    }

    /// Its real name: what the server calls it, once it says.
    var name: String { got?.name ?? ref.name }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = XbinColor.uiShade(XbinPalette.bg)
        words.backgroundColor = view.backgroundColor
        fill(words)
        draw()
    }

    /// Its page is in front.
    func wanted() {
        guard case .none = state else { return }
        state = .loading(0)
        draw()
        load = Task { [weak self, loader, ref] in
            do {
                let got = try await loader.fetch(ref) { [weak self] part in
                    guard let self, case .loading = state else { return }
                    state = .loading(part)
                    draw()
                }
                guard let self, !Task.isCancelled else { return TileFilesFolder.remove(got.url) }
                come(got)
            } catch {
                guard let self, !Task.isCancelled else { return }
                state = .failed((error as? TileFileProblem)?.words ?? "The file didn't come")
            }
            self?.draw()
            self?.changed?()
        }
    }

    /// It is here: drawn, or said what it is.
    private func come(_ got: TileFileLoader.Got) {
        look = Self.given(got).flatMap { file in
            FileLooks.controller(file, links: canOpenLinks) { [weak self] ok in
                guard let self else { return }
                if ok { seen = true; draw() } else { undrawn() }
            }
        }
        state = look == nil ? .strange(got) : .there(got)
    }

    /// What was to draw it can't.
    private func undrawn() {
        guard case .there(let got) = state else { return }
        look?.willMove(toParent: nil)
        look?.viewIfLoaded?.removeFromSuperview()
        look?.removeFromParent()
        look = nil
        state = .strange(got)
        draw()
    }

    /// The file as it is drawn; nil: nothing to draw.
    private static func given(_ got: TileFileLoader.Got) -> URL? {
        let folder = got.url.deletingLastPathComponent().appendingPathComponent("view")
        let head = (try? FileHandle(forReadingFrom: got.url)).flatMap { h in defer { try? h.close() }; return try? h.read(upToCount: 512) } ?? Data()
        switch FilePreviewPlan.of(name: got.name, mime: got.mime, head: head) {
        case .shareOnly: return nil
        case .show(let name):
            // (a folder of its own: the file as it is keeps its own name, which Share takes)
            return name == got.name ? got.url : copy(to: folder, name) { try FileManager.default.copyItem(at: got.url, to: $0) }
        case .text(let name):
            return copy(to: folder, name) { to in
                if got.bytes > 8 << 20 { return try FileManager.default.copyItem(at: got.url, to: to) }
                try FilePreviewPlan.text(Data(contentsOf: got.url)).write(to: to)
            }
        }
    }

    private static func copy(to folder: URL, _ name: String, _ write: (URL) throws -> Void) -> URL? {
        let to = folder.appendingPathComponent(name)
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try write(to)
            return to
        } catch { return nil }
    }

    private func draw() {
        guard isViewLoaded else { return }
        var c: UIContentUnavailableConfiguration
        switch state {
        case .there:
            if let look, look.parent == nil {
                addChild(look)
                fill(look.view)
                look.didMove(toParent: self)
                view.bringSubviewToFront(words) // (until it is there to see)
            }
            if seen { words.isHidden = true; return }
            c = .loading()
            c.text = name
        case .none:
            c = .loading()
            c.text = name
        case .loading(let part):
            c = .loading()
            c.text = name
            c.secondaryText = part > 0 ? XbinKit.percent(part) : nil
        case .failed(let why):
            c = .empty()
            c.image = UIImage(systemName: "exclamationmark.triangle")
            c.text = name
            c.secondaryText = why
            offer("Try again", &c) { [weak self] in
                self?.state = .none
                self?.wanted()
            }
        case .strange(let got):
            let kind = XbinFileKind(name: got.name, mime: got.mime)
            c = .empty()
            c.image = UIImage(systemName: kind.symbol)
            c.text = name
            c.secondaryText = [kind.word, XbinFileWords.size(Double(got.bytes))].filter { !$0.isEmpty }.joined(separator: ", ")
            offer("Share", &c) { [weak self] in self?.share?() }
        }
        words.configuration = c
        words.isHidden = false
    }

    private func offer(_ title: String, _ c: inout UIContentUnavailableConfiguration, _ act: @escaping @MainActor () -> Void) {
        c.button = .filled()
        c.button.title = title
        c.buttonProperties.primaryAction = UIAction { _ in act() }
    }

    /// Under the viewer's bar, down to the edge.
    private func fill(_ v: UIView) {
        v.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(v)
        NSLayoutConstraint.activate([
            v.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor), v.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            v.leadingAnchor.constraint(equalTo: view.leadingAnchor), v.trailingAnchor.constraint(equalTo: view.trailingAnchor),
        ])
    }

    /// The viewer is closed.
    func over() {
        load?.cancel()
        if let got { TileFilesFolder.remove(got.url) }
        state = .none
    }
}
