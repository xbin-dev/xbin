import Foundation
import UIKit
import XbinCore
import XbinRenderer

/// What the app does when a tile's code asks (D420–D422, native/spec/tree.md
/// §5): a toast, an undo, a tap of the haptics, a choice, files, a contact, a
/// scanned code, a calendar entry, a link out. The arguments were read and
/// bounded by ``NativeTileCall/check(_:_:tile:known:calendar:)`` — whatever
/// posted them; here it is decided whether the moment is the tile's:
///
/// - a screen of the system's opens only over the tile the person looks at
///   (``TileFront``), one at a time in the whole app, and no more than three
///   in a row with nobody touching the tile (``NativeCallGate``);
/// - the person picks, the tile gets what was picked — never the contacts,
///   the camera or the calendar behind it;
/// - an answer goes to the runtime that asked, once: after a reload the ids
///   are another runtime's.
///
/// One per runtime (``NativeTileRuntime/calls``). The renderer's
/// ``XbinServices`` closures end in the same functions (``fill(_:)``).
@MainActor
final class TileCalls {
    private weak var rt: NativeTileRuntime?
    private var gate = NativeCallGate()
    let undos = TileUndos()
    /// Where the window shows the tile (beside the workspace agent's column, a part of it).
    var pane: CGRect?
    /// Counts the runtime's documents: a call of the one before a reload is answered to nobody.
    private var document = 0

    /// The screen a tile has up now, in the whole app.
    private static var screen: Screen?
    private struct Screen {
        weak var owner: TileCalls?
        var what: String
        let id = UUID()
        weak var controller: UIViewController?
    }

    func attach(_ rt: NativeTileRuntime) { self.rt = rt }
    var runtime: NativeTileRuntime? { rt }

    // MARK: The runtime's life

    /// The person did something in the tile (an event the app sent it).
    func acted() { gate.acted() }

    /// Debug builds' log (XBIN_E2E_APPLOG=xbin-calls): what was asked, and what came of it.
    private func log(_ what: String) {
        #if DEBUG
        NSLog("xbin-calls %@ %@", rt?.tile.path ?? "-", what)
        #endif
    }

    /// The tile's screen went, or another lies over it: its toast and its undos go too.
    func left() {
        log("left")
        rt?.dictation.left() // (and what was said into it, D426)
        TileToast.shared.end("gone", of: self)
        undos.dropAll()
    }

    /// The document ended (a reload, a crash, the runtime stopped).
    func ended() {
        document += 1
        left()
        if let s = Self.screen, s.owner === self {
            s.controller?.presentingViewController?.dismiss(animated: true)
            Self.screen = nil
        }
    }

    // MARK: Calls

    /// A call that is one of D421's: true when it was (and is answered).
    func perform(_ c: BridgeCall) -> Bool {
        guard let rt, NativeTileCall.names.contains(c.what) else { return false }
        let ask = Ask(calls: self, id: c.id, what: c.what, document: document)
        switch NativeTileCall.check(c.what, c.args, tile: rt.tile.path, known: rt.workspace.catalog.tiles.map(\.path)) {
        case .failure(let why): ask.refuse(why.reason)
        case .success(let call): run(call, ask)
        }
        return true
    }

    /// One call to answer: once, and only to the document that asked.
    @MainActor
    struct Ask {
        weak var calls: TileCalls?
        let id: JSONValue
        let what: String
        let document: Int

        var live: Bool { calls?.document == document }

        func answer(_ v: JSONValue) {
            guard live else { return }
            calls?.rt?.call(.resolve(id: id, value: v))
        }

        func refuse(_ why: String) {
            guard live else { return }
            calls?.log("\(what) refused: \(why)")
            calls?.rt?.call(.resolve(id: id, value: .null, error: "\(what): \(why)"))
        }
    }

    private static let notInFront = "only while the tile is in front"

    private func run(_ call: NativeTileCall, _ ask: Ask) {
        guard let rt else { return }
        switch call {
        case .haptic(let kind):
            // fire and forget: nothing waits for an answer
            if TileFront.isOpen(rt), gate.admitHaptic(at: Date()) { Haptics.play(kind) }
        case .dropUndo(let id):
            undos.drop(id)
            ask.answer(true)
        case .undo(let id, let label):
            guard TileFront.isOpen(rt), let window = TileFront.window() else { ask.refuse(Self.notInFront); return }
            keep(id, label, window)
            ask.answer(true)
        case .toast(let t):
            Task { [weak self] in
                // nobody looks: there is no one to tell
                guard let self, let top = await TileFront.settled(rt), let window = TileFront.window(), ask.live else { ask.answer("gone"); return }
                if let id = t.undo { keep(id, NativeWords.line(.string(t.text), 60), window) }
                TileToast.shared.show(t, of: self, over: top) { how in ask.answer(.string(how)) } press: { [weak self] in
                    guard let self else { return }
                    guard let id = t.undo else { TileToast.shared.end("action", of: self); return }
                    if !self.undoAsked(id) { TileToast.shared.end("gone", of: self) }
                }
            }
        case .choose(let c):
            show(ask) { top, done in TileChoice.present(c, over: top) { done($0.map(JSONValue.string) ?? .null) } }
        case .preview(let files, let index):
            show(ask) { [weak self] _, done in
                guard let rt = self?.rt else { return nil }
                TileFilePreview.show(files: files.map { XbinFileRef(src: $0.src, name: $0.shownName, mime: $0.mime) }, index: index, runtime: rt)
                done(true)
                return nil
            }
        case .contact(let kind, let multiple):
            show(ask) { _, done in
                Task {
                    let l = await TileContactPicker.pick(XbinContactRequest(kind: kind == .tel ? .tel : .email, multiple: multiple))
                    done(l.isEmpty ? .null : .array(l.map { ["name": .string($0.name), "value": .string($0.value)] }))
                }
                return nil
            }
        case .scan:
            guard TileScan.available else { ask.refuse("this device can't scan, or the camera isn't allowed"); return }
            // (its path, as every dialog of a tile's says it: a title is the tile's to choose)
            let path = rt.tile.path
            show(ask) { top, done in
                TileScan.present(for: path, over: top) { code in done(code.map { ["text": .string($0.text), "format": .string($0.format)] } ?? .null) }
            }
        case .addEvent(let e):
            show(ask) { top, done in TileEventSheet.present(e, over: top) { done($0 ? "saved" : "cancelled") } }
        }
    }

    /// Opens one screen over the tile, when it is in front and nothing of a
    /// tile's is up. `body` presents it and says once how it ended.
    private func show(_ ask: Ask, _ body: @escaping @MainActor (UIViewController, @escaping @MainActor (JSONValue) -> Void) -> UIViewController?) {
        guard let rt else { return }
        if let s = Self.screen, s.owner != nil {
            if s.what == "choose", ask.what == "choose" { ask.answer(.null) } else { ask.refuse("another screen is open") }
            return
        }
        guard TileFront.isOpen(rt) else { ask.refuse(Self.notInFront); return }
        guard gate.admitScreen() else { ask.refuse("not again before something is touched in the tile"); return }
        let mine = Screen(owner: self, what: ask.what)
        Self.screen = mine
        let done: @MainActor (JSONValue) -> Void = { [weak self] v in
            if Self.screen?.id == mine.id { Self.screen = nil }
            // something chosen is something done; closing it again and again is not
            if v != .null, v != "cancelled", ask.what != "preview" { self?.acted() }
            ask.answer(v)
        }
        Task {
            guard let top = await TileFront.settled(rt), ask.live, Self.screen?.id == mine.id else {
                if Self.screen?.id == mine.id { Self.screen = nil }
                ask.refuse(Self.notInFront)
                return
            }
            let vc = body(top, done)
            if Self.screen?.id == mine.id { Self.screen?.controller = vc }
        }
    }

    // MARK: Undo

    private func keep(_ id: String, _ label: String, _ window: UIWindow) {
        log("offers \(id): \(label)")
        undos.keep(id, label, in: window) { [weak self] in self?.undoAsked(id) }
    }

    /// The person asked: the toast's button, a shake, three fingers, ⌘Z. Once,
    /// whichever way (the runtime runs an id once too).
    @discardableResult
    private func undoAsked(_ id: String) -> Bool {
        guard undos.drop(id) else { log("undo \(id): not waiting"); return false }
        log("undo \(id)")
        Haptics.send()
        acted()
        rt?.call(.undo(id))
        TileToast.shared.end("action", of: self, undo: id)
        return true
    }

    // MARK: Leaving the app

    /// `xbin.native.open`, checked and granted (``NativeCallAction``): only
    /// from a tile on screen, as often as a screen — from its card once for
    /// each touch, never by itself.
    func open(_ c: BridgeCall, _ url: URL) {
        let ask = Ask(calls: self, id: c.id, what: c.what, document: document)
        guard let rt, UIApplication.shared.applicationState == .active else { ask.refuse("only while the tile is on screen"); return }
        // (a screen gone back from is kept for the way forward, its runtime running: it isn't on screen)
        let front = TileFront.isOpen(rt)
        guard front || NativeRuntimePool.shared.isCardShown(rt) else { ask.refuse("only while the tile is on screen"); return }
        guard gate.admitScreen(card: !front) else { ask.refuse("not again before something is touched in the tile"); return }
        UIApplication.shared.open(url, options: [:]) { opened in ask.answer(.bool(opened)) }
    }

    /// A link the person tapped in the tile's words (`cap:open-links`, asked
    /// by the caller), by the one rule of ``NativeLink/checkOpen(_:)``.
    static func openExternally(_ url: URL) {
        guard case .success(let link) = NativeLink.checkOpen(url.absoluteString), case .success(let u) = link.open(canOpenLinks: true) else { return }
        UIApplication.shared.open(u, options: [:], completionHandler: nil)
    }

    // MARK: The renderer's

    /// What a node of the tree asks for (`files`, a `tokenfield`'s contacts, a
    /// swipe's tap): the same functions, without the tile's code in between.
    func fill(_ s: inout XbinServices) {
        s.haptic = { Haptics.play($0) }
        s.openFiles = { [weak self] files, index in
            guard let rt = self?.rt else { return }
            TileFilePreview.show(files: files, index: index, runtime: rt)
        }
        s.pickContacts = { await TileContactPicker.pick($0) }
    }
}

/// Whether a tile is what the person looks at, and what a screen is shown from.
@MainActor
enum TileFront {
    /// The tile's own screen (not only its card) shows, nothing of the app's
    /// over it: no switcher, no lock, no sheet of the app's — an approval of
    /// the workspace agent's least of all — and no other tile's window.
    static func isOpen(_ rt: NativeTileRuntime) -> Bool {
        let app = AppModel.shared
        guard !rt.stopped, rt.visible == true, NativeRuntimePool.shared.isOpen(rt), !app.locked,
              let scene = app.focusedScene, scene.selectedID == rt.workspace.id, let nav = scene.existingNav(rt.workspace.id),
              !scene.showSwitcher, !scene.showInbox, !scene.showSettings, !scene.showConnection, scene.addRequest == nil,
              scene.agentReview == nil, scene.agentPanel == nil, scene.tileAct == nil else { return false }
        if rt.isAgent { return scene.showAgent }
        guard case .tile(let path, let sub, _)? = nav.surface, path == rt.tile.path, sub.isEmpty, nav.windows.isEmpty else { return false }
        return !(scene.showAgent && window()?.traitCollection.horizontalSizeClass != .regular)
    }

    /// The window in front.
    static func window() -> UIWindow? {
        UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            .first { $0.activationState == .foregroundActive }?.windows.first(where: \.isKeyWindow)
    }

    enum Top {
        case ready(UIViewController)
        /// Something comes or goes: the confirmation a button asked, a sheet of the tile's own.
        case moving
        case none
    }

    static func top(_ rt: NativeTileRuntime) -> Top {
        guard isOpen(rt), let window = window(), var top = window.rootViewController else { return .none }
        var shown = 0
        while let next = top.presentedViewController {
            if next.isBeingDismissed || next.isBeingPresented || next is UIAlertController { return .moving }
            shown += 1
            top = next
        }
        // the tile's own sheets, and the sheet the agent's view sits in: anything more is the app's
        let own = ownSheets(rt) + (rt.isAgent && window.traitCollection.horizontalSizeClass != .regular ? 1 : 0)
        return shown <= own ? .ready(top) : .moving
    }

    /// How many sheets the tile's tree says are open.
    static func ownSheets(_ rt: NativeTileRuntime) -> Int {
        guard let root = rt.store.tree.root else { return 0 }
        var n = 0
        var work = [root]
        while let x = work.popLast() {
            if x.type == "sheet" {
                guard x.props["open"] != false else { continue }
                if x.props["edge"] != "leading" { n += 1 }
            }
            work.append(contentsOf: x.children)
        }
        return n
    }

    /// The controller to show a screen from, once what comes or goes has: a
    /// moment at most, then nil.
    static func settled(_ rt: NativeTileRuntime) async -> UIViewController? {
        for _ in 0..<60 {
            switch top(rt) {
            case .ready(let vc): return vc
            case .none: return nil
            case .moving: try? await Task.sleep(for: .milliseconds(25))
            }
        }
        return nil
    }
}

/// `xbin.native.choose`: the system's sheet of actions — a popover on a
/// regular width, from what was tapped last. (The system's sheet draws no
/// icons.)
@MainActor
enum TileChoice {
    static func present(_ c: NativeChoice, over top: UIViewController, done: @escaping @MainActor (String?) -> Void) -> UIViewController {
        let sheet = UIAlertController(title: c.title, message: c.message, preferredStyle: .actionSheet)
        // taken down by something else than a tap (its screen went): no choice
        let once = OneAnswer<String?>(otherwise: nil, done)
        for o in c.options {
            let a = UIAlertAction(title: o.label, style: o.destructive ? .destructive : .default) { _ in once.say(o.id) }
            a.isEnabled = !o.disabled
            sheet.addAction(a)
        }
        sheet.addAction(UIAlertAction(title: c.cancel, style: .cancel) { _ in once.say(nil) })
        if let pop = sheet.popoverPresentationController, let view = top.view, UIDevice.current.userInterfaceIdiom == .pad
            || top.traitCollection.horizontalSizeClass == .regular {
            pop.sourceView = view
            if let r = control(in: view) {
                pop.sourceRect = r
            } else {
                pop.sourceRect = CGRect(x: view.bounds.midX, y: view.bounds.midY, width: 1, height: 1)
                pop.permittedArrowDirections = []
            }
        }
        top.present(sheet, animated: true)
        return sheet
    }

    /// What was tapped last — with VoiceOver what it is on: its double tap may land anywhere.
    private static func control(in view: UIView) -> CGRect? {
        if UIAccessibility.isVoiceOverRunning {
            guard let e = UIAccessibility.focusedElement(using: .notificationVoiceOver) as? NSObject, let window = view.window,
                  let screen = window.windowScene?.screen else { return nil }
            let r = view.convert(window.convert(e.accessibilityFrame, from: screen.coordinateSpace), from: nil)
            return view.bounds.intersects(r) ? r : nil
        }
        return TileAnchor.of(view.window)?.lastTouch(in: view).map { CGRect(x: $0.x - 8, y: $0.y - 8, width: 16, height: 16) }
    }
}

/// Says one answer, once — `otherwise` when what would have said it is gone.
@MainActor
final class OneAnswer<Value: Sendable> {
    private var then: (@MainActor (Value) -> Void)?
    private let otherwise: Value

    init(otherwise: Value, _ then: @escaping @MainActor (Value) -> Void) {
        self.otherwise = otherwise
        self.then = then
    }

    func say(_ v: Value) {
        let f = then
        then = nil
        f?(v)
    }

    isolated deinit { say(otherwise) }
}
