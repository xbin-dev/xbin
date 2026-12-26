import Foundation
import SwiftUI
import XbinCore
import XbinRenderer

/// A native tile's escape hatches (plans/native.md §8.4, §8.5; docs/native.md
/// "Escape hatches"): what the renderer's `terminal`, `canvas` and composer
/// attach button get from the app (``XbinServices``). Everything runs AS
/// THE TILE — its frame token, its own paths only (TileResource) — never
/// as the user. One per runtime: the terminals and canvas islands live per
/// node key while the node is in the tree, so re-renders (and expanding a
/// terminal) keep their sockets and pages.
@MainActor
final class TileHatches {
    let workspace: WorkspaceModel
    let tile: TileInfo
    let attach: TileAttachFlow
    private var terminals: [String: TileTerminalController] = [:]
    private var islands: [String: (url: URL, controller: WebTileController)] = [:]
    /// Its `player`s, one per node key while the node is in the tree (D419):
    /// they play on while scrolled away, and stop with the tile's screen.
    private var players: [String: XbinPlayer] = [:]
    /// The `html` islands that are as tall as their page (canvas rev 3).
    private var letters: [String: LetterPage] = [:]
    /// The navigation of the window the tile is shown in (NativeTileScreen
    /// sets it): an island's `xbin.window` pushes there, never onto another
    /// window's. Nil answers `xbin.window` with null.
    weak var nav: WorkspaceNav? {
        didSet { islands.values.forEach { $0.controller.nav = nav } }
    }

    init(workspace: WorkspaceModel, tile: TileInfo) {
        self.workspace = workspace
        self.tile = tile
        attach = TileAttachFlow(workspace: workspace, tile: tile.path)
    }

    private var known: [String] { workspace.catalog.tiles.map(\.path) }

    /// `terminal`: the tile's pty socket in SwiftTerm.
    func terminal(_ r: XbinTerminalRequest) -> AnyView {
        let c: TileTerminalController
        if let existing = terminals[r.key], existing.src == r.src {
            c = existing
            if existing.requestTitle != r.title { existing.requestTitle = r.title }
        } else {
            terminals[r.key]?.stop()
            c = TileTerminalController(workspace: workspace, tile: tile.path, request: r, known: known,
                                       canOpenLinks: tile.canOpenLinks)
            terminals[r.key] = c
        }
        return r.fills ? AnyView(TileTerminalStage(controller: c)) : AnyView(TileTerminalElement(controller: c))
    }

    /// `canvas`: static no-script html, or a page of the tile in an island.
    func canvas(_ r: XbinCanvasRequest) -> AnyView {
        if let html = r.html {
            guard r.fit else {
                return AnyView(StaticCanvas(html: html, zoom: r.zoom, pictures: r.pictures, onLink: r.onLink, selection: r.selection, onSelection: r.onSelection))
            }
            let letter = letters[r.key] ?? LetterPage(unit: r.height)
            letters[r.key] = letter
            return AnyView(LetterIsland(letter: letter, request: r))
        }
        guard let src = r.src, let path = TileResource.pagePath(src, tile: tile.path, known: known),
              let url = TileResource.schemeURL(workspace: workspace.id, path: path) else {
            return AnyView(CanvasRefused(src: r.src ?? ""))
        }
        let c: WebTileController
        if let island = islands[r.key], island.url == url, (island.controller.fit != nil) == r.fit {
            c = island.controller
        } else {
            islands[r.key]?.controller.close()
            c = WebTileController(workspace: workspace, tile: tile.path, canOpenLinks: tile.canOpenLinks, url: url, island: true, fit: r.fit ? r.height : nil)
            c.nav = nav
            islands[r.key] = (url, c)
        }
        (c.webView as? IslandWebView)?.offer(r.selection, r.onSelection)
        return AnyView(CanvasIsland(controller: c, tile: tile.path, height: r.height))
    }

    /// The composer's attach button: the pickers, then the uploads.
    func upload(_ r: XbinAttachRequest) async -> [XbinUpload] {
        await attach.run(r)
    }

    /// The tile's own files, by its frame token (D419).
    var files: TileFileLoader {
        TileFileLoader(transport: workspace.transport, tile: tile.path, known: known, frameTokens: workspace.frameTokens)
    }

    /// `player`: the one of its node, a new one for another file.
    func player(_ r: XbinPlayerRequest) -> XbinPlayer {
        if let p = players[r.key], p.request.src == r.src, p.request.video == r.video { return p }
        // (asked while a view is drawn: the old one stops after)
        if let old = players[r.key] { Task { old.stop() } }
        let p = XbinPlayer(request: r) { [weak self] r, progress in
            guard let loader = self?.files else { throw CancellationError() }
            return try await TileMedia.open(r, loader: loader, progress: progress)
        }
        players[r.key] = p
        return p
    }

    /// The tile's screen isn't in front any more: nothing of it is heard.
    func hush() { players.values.forEach { $0.send(.pause) } }

    /// Drops the terminals and islands whose nodes left the tree.
    func prune(_ tree: Tree) {
        for (k, c) in terminals where !tree.contains(k) {
            c.stop()
            terminals[k] = nil
        }
        for (k, i) in islands where !tree.contains(k) {
            i.controller.close()
            islands[k] = nil
        }
        for (k, p) in players where !tree.contains(k) {
            p.stop()
            players[k] = nil
        }
        for (k, l) in letters where !tree.contains(k) {
            l.close()
            letters[k] = nil
        }
    }

    /// The tile's files changed (a reload — pull to refresh, the `reload`
    /// event): its canvas pages load again. Terminals keep their sockets
    /// (the pty is the backend's; a changed `src` reconnects on its own).
    func reloadPages() {
        islands.values.forEach { $0.controller.reload() }
    }

    /// The runtime stopped: every socket and page goes, and a pick still
    /// open answers "nothing" (its caller never waits forever).
    func stopAll() {
        attach.picker.cancel()
        terminals.values.forEach { $0.stop() }
        islands.values.forEach { $0.controller.close() }
        players.values.forEach { $0.stop() }
        letters.values.forEach { $0.close() }
        terminals = [:]
        islands = [:]
        players = [:]
        letters = [:]
    }

    /// The renderer's services for these hatches.
    func services(copy: @escaping @MainActor (String) -> Void, openLink: (@MainActor (URL) -> Void)?,
                  imageData: (@MainActor (String) async throws -> Data)?) -> XbinServices {
        // Typed locals: Xcode's type checker gave up on inline closures in
        // one big initializer call (native/AGENTS.md, 1904702).
        let terminal: @MainActor (XbinTerminalRequest) -> AnyView = { [weak self] r in
            self?.terminal(r) ?? AnyView(EmptyView())
        }
        let canvas: @MainActor (XbinCanvasRequest) -> AnyView = { [weak self] r in
            self?.canvas(r) ?? AnyView(EmptyView())
        }
        let attach: @MainActor (XbinAttachRequest) async -> [XbinUpload] = { [weak self] r in
            guard let self else { return [] }
            return await self.upload(r)
        }
        var s = XbinServices(copy: copy, openLink: openLink, imageData: imageData, terminal: terminal, canvas: canvas,
                             attach: attach)
        media(&s)
        return s
    }

    /// Files, sound and film, and what is pasted (D419).
    private func media(_ s: inout XbinServices) {
        let sources: @MainActor (XbinAttachRequest) -> [AttachSource] = { TilePicker.sources($0.from, accept: $0.accept) }
        let pasted: @MainActor (XbinAttachRequest, [NSItemProvider]) async -> [XbinUpload] = { [weak self] r, items in
            await self?.attach.run(r, given: items) ?? []
        }
        let act: @MainActor (XbinFileRef, XbinFileAction) -> Void = { [weak self] file, action in
            guard let self else { return }
            TileFileActions.run(action, file, loader: self.files, flow: self.attach)
        }
        let player: @MainActor (XbinPlayerRequest) -> XbinPlayer? = { [weak self] r in self?.player(r) }
        s.attachSources = sources
        s.attachPasted = pasted
        s.fileAction = act
        s.player = player
        if UIDevice.current.userInterfaceIdiom == .pad {
            let drag: @MainActor (XbinFileRef) -> NSItemProvider? = { [weak self] file in
                (self?.files).map { TileFileActions.drag(file, loader: $0) }
            }
            s.dragFile = drag
        }
    }
}
