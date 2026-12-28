#if canImport(UIKit)
import Observation
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

// MARK: - What the app provides

/// App services the renderer calls — everything that needs the network, the
/// workspace session or a platform picker stays in the app (plans/native.md
/// §7.5, §8.4, §8.5). Each is optional; without it the renderer draws a
/// neutral placeholder (images, terminal, canvas) or hides the affordance
/// (attach).
public struct XbinServices {
    /// A button's `copy` and a code block's copy button (default: the
    /// general pasteboard).
    public var copy: @MainActor (String) -> Void
    /// A button's `copy` with `copyFormat: "markdown"`: the Markdown source,
    /// as plain text only (default: ``XbinPasteboard/copyMarkdown(_:)``) —
    /// a message's Copy as Markdown. (Until 2026-12-16 it was rich text
    /// beside its plain text, #34; the owner asked for the raw markdown.)
    public var copyMarkdown: @MainActor (String) -> Void
    /// A tapped markdown link, after the tile's `link` event. The app opens
    /// it only when the tile has `cap:open-links` (§8.2); nil: never opened.
    public var openLink: (@MainActor (URL) -> Void)?
    /// Learn more under a `tip` (D414): the app shows that page of xbin's
    /// docs (`/docs/<page>.md#<section>`, checked: ``XbinTip/isDoc(_:)``)
    /// over the tile. Nil: a tip has its words alone.
    public var openDocs: (@MainActor (String) -> Void)?
    /// The bytes of a tile-relative image `src`, fetched with the tile's
    /// frame token (never through the bridge). `data:` sources are decoded by
    /// the renderer itself (≤ 256 KiB).
    public var imageData: (@MainActor (String) async throws -> Data)?
    /// The view for a `terminal` element: the app's terminal connected as the
    /// tile to `src` (§8.5).
    public var terminal: (@MainActor (XbinTerminalRequest) -> AnyView)?
    /// The view for a `canvas` element: a WebView island in the tile's
    /// sandbox (`src`) or a no-script static page (`html`).
    public var canvas: (@MainActor (XbinCanvasRequest) -> AnyView)?
    /// The composer's attach button: the app shows its pickers, uploads the
    /// bytes to the tile-relative `upload.path` with the frame token, and
    /// returns what the server answered per file (§8.4). Nil: no attach
    /// button.
    public var attach: (@MainActor (XbinAttachRequest) async -> [XbinUpload])?
    /// The view for a `request` or `session` element (D233): the two nodes
    /// a tile places by id and THE APP draws — what waits and Review…, a
    /// tile agent's status and Open — from xbind's own reading, with the
    /// person's session. Nothing of the tile's tree but the id reaches it.
    /// The app provides it only for the tile it shows as the person's
    /// workspace agent; nil (every other tile, previews, snapshots): the
    /// renderer draws an inert placeholder, never a button.
    public var trustedNode: (@MainActor (XbinTrustedNode) -> AnyView)?
    /// The app's mic for a composer that asks for it (`dictate`, D426): it
    /// turns what is said into text on the device and shows it; the tile is
    /// told the words the person accepted, as if typed. Nil: no mic (the
    /// keyboard's own dictation stays).
    public var dictation: (any XbinDictation)?
    /// The app gives the mic to a composer that didn't ask: the person's
    /// workspace agent's (D241).
    public var dictatesUnasked = false
    /// The label above a composer's quick replies, where the app says whose
    /// suggestions they are ("Suggested by your agent: tap to edit, then
    /// send"); nil: none.
    public var suggestionsLabel: String?
    /// The app's way to put the caret in a composer of the tile's tree
    /// (the workspace agent's message box, when the person chose "Or tell
    /// your agent what to do instead…" on its docked approval, D335); nil:
    /// only the person's tap does.
    public var composerFocus: XbinComposerFocus?
    /// Runs a node's `action` (D350, native/spec/tree.md §14) — what a tap
    /// or a control's change does when no live handler takes it: the app
    /// checks it (``NativeAction/check(_:tile:known:valued:)``: a call only
    /// to the tile's own API), runs it with the tile's own credential, and
    /// answers what came of a call (nil for the other kinds, or a refusal).
    /// The renderer has asked a call's `confirm` first and shows the
    /// control busy meanwhile; a live runtime that listens hears `done`.
    /// Nil: no action runs (previews, snapshots).
    public var action: (@MainActor (XbinActionRequest) async -> NativeActionResult?)?
    /// Opens files of the tile's in the app's viewer, at the
    /// one tapped; the app loads each with the frame token when it is shown
    /// (D419: `files`, a message's files). Nil: they don't open.
    public var openFiles: (@MainActor ([XbinFileRef], Int) -> Void)?
    /// What a long press on a file of the tile's asks for (D419, `files`):
    /// the app fetches it with the frame token, then shares, saves or copies
    /// it. Nil: no such menu.
    public var fileAction: (@MainActor (XbinFileRef, XbinFileAction) -> Void)?
    /// A file of the tile's to drag into another app on an iPad: fetched
    /// when it is dropped. Nil (on an iPhone too): it can't be dragged.
    public var dragFile: (@MainActor (XbinFileRef) -> NSItemProvider?)?
    /// Where an attach request's files can come from on this device
    /// (``AttachSource/available(_:filter:camera:scanner:)``): several make
    /// its button a menu. Nil: the app asks.
    public var attachSources: (@MainActor (XbinAttachRequest) -> [AttachSource])?
    /// Uploads what was pasted or dropped into a text, by the rules of
    /// ``attach`` (D419). Nil: a text takes text alone.
    public var attachPasted: (@MainActor (XbinAttachRequest, [NSItemProvider]) async -> [XbinUpload])?
    /// The player of a `player` element (D419): the app keeps one per key
    /// while the element is in the tree, so it plays on when it is scrolled
    /// away, and stops it when the tile's screen goes. Nil: its controls are
    /// drawn and do nothing.
    public var player: (@MainActor (XbinPlayerRequest) -> XbinPlayer?)?
    /// The person's contacts, in the system's own list (D419: `tokenfield`
    /// `contacts`): what they chose, and nothing else; empty: nothing. Nil:
    /// no button.
    public var pickContacts: (@MainActor (XbinContactRequest) async -> [XbinContact])?
    /// A tap of the app's haptics, by the person's setting (D419).
    public var haptic: (@MainActor (XbinHaptic) -> Void)?

    @MainActor
    public init(
        copy: @escaping @MainActor (String) -> Void = { UIPasteboard.general.string = $0 },
        copyMarkdown: @escaping @MainActor (String) -> Void = { XbinPasteboard.copyMarkdown($0) },
        openLink: (@MainActor (URL) -> Void)? = nil,
        imageData: (@MainActor (String) async throws -> Data)? = nil,
        terminal: (@MainActor (XbinTerminalRequest) -> AnyView)? = nil,
        canvas: (@MainActor (XbinCanvasRequest) -> AnyView)? = nil,
        attach: (@MainActor (XbinAttachRequest) async -> [XbinUpload])? = nil,
        trustedNode: (@MainActor (XbinTrustedNode) -> AnyView)? = nil
    ) {
        self.copy = copy
        self.copyMarkdown = copyMarkdown
        self.openLink = openLink
        self.imageData = imageData
        self.terminal = terminal
        self.canvas = canvas
        self.attach = attach
        self.trustedNode = trustedNode
    }
}

/// Asks the composer of a tile's tree for the caret (``XbinServices/
/// composerFocus``): each ``request()`` puts it in the message box and
/// brings the keyboard up, once.
@MainActor
@Observable
public final class XbinComposerFocus {
    /// How many times the caret was asked for; the composer acts on a change.
    public private(set) var asked = 0

    public init() {}

    public func request() { asked &+= 1 }
}

/// A node's action to run (``XbinServices/action``): the action as the
/// tile wrote it (the app checks it), the node, and for a control the value
/// it changed to (a call carries it as the body's `value`) or a `kv`'s row.
public struct XbinActionRequest: Sendable, Equatable {
    /// The node's key.
    public let key: String
    /// The primitive (`button`, `stepper`, `kv`, …).
    public let type: String
    /// The action, as on the wire.
    public let action: JSONValue
    /// A valued control's new value (toggle, picker, stepper, slider).
    public let value: JSONValue?
    /// A `kv`'s tapped row.
    public let index: Int?

    public init(key: String, type: String, action: JSONValue, value: JSONValue? = nil, index: Int? = nil) {
        self.key = key
        self.type = type
        self.action = action
        self.value = value
        self.index = index
    }

    /// Whether it follows a control's change (a call is the only kind there).
    public var valued: Bool { NativeAction.valued.contains(type) }
}

/// A `terminal` element to draw.
public struct XbinTerminalRequest: Sendable, Hashable {
    /// The node key (stable while the element exists: keep one session per key).
    public let key: String
    /// Tile-relative WebSocket path of the tile's pty endpoint.
    public let src: String
    public let title: String?
    /// It has the screen to itself: typed into where it is, no box of its own.
    public var fills: Bool = false
}

/// A `canvas` element to draw.
public struct XbinCanvasRequest: Sendable, Hashable {
    public let key: String
    /// A tile page (tile-relative), loaded in the tile's sandbox.
    public let src: String?
    /// Static HTML, shown with a no-script CSP.
    public let html: String?
    /// Points (the `height` token; 160 by default).
    public let height: Double
    /// Rev 2 (D208): the island takes the rest of its screen — the renderer
    /// gives it the room; its page scrolls and pinch-zooms itself.
    public var fill: Bool = false
    /// Rev 2: the page zoom (`WKWebView.pageZoom`), 0.5 to 3.
    public var zoom: Double = 1
    /// Rev 2: a tapped link in `html`, as ``CanvasDocument/href(_:)`` has it
    /// — handed to the tile as `link {href}`; nil when the tile doesn't
    /// listen. A link never navigates either way.
    public var onLink: (@MainActor @Sendable (String) -> Void)?
    /// Rev 3 (D419): the island is as tall as its page (``CanvasFit``): it
    /// sets its own height, `height` until the page is measured.
    public var fit: Bool = false
    /// Rev 3: `html` may load pictures from https addresses.
    public var pictures: Bool = false
    /// Rev 3: the tile's own items in the menu over selected words, and what
    /// a choice does: its id and the words.
    public var selection: [SelectionItem] = []
    public var onSelection: (@MainActor (String, String) -> Void)?

    public init(key: String, src: String?, html: String?, height: Double) {
        self.key = key
        self.src = src
        self.html = html
        self.height = height
    }

    public static func == (a: XbinCanvasRequest, b: XbinCanvasRequest) -> Bool {
        a.key == b.key && a.src == b.src && a.html == b.html && a.height == b.height && a.fill == b.fill
            && a.zoom == b.zoom && (a.onLink == nil) == (b.onLink == nil)
            && a.fit == b.fit && a.pictures == b.pictures && a.selection == b.selection
    }

    public func hash(into h: inout Hasher) {
        h.combine(key)
        h.combine(src)
        h.combine(html)
        h.combine(height)
        h.combine(fill)
        h.combine(zoom)
        h.combine(onLink == nil)
        h.combine(fit)
        h.combine(pictures)
        h.combine(selection)
    }
}

/// A composer or an `attach` button asked to attach files.
public struct XbinAttachRequest: Sendable, Hashable {
    public let key: String
    /// The HTTP method and tile-relative path to upload to (`upload`).
    public let method: String
    public let path: String
    /// The `accept` filter (`image/*,.pdf`), if any.
    public let accept: String?
    /// Where from (`button` rev 6 `attach.from`).
    public var from: [AttachSource] = AttachSource.usual
    /// More than one at a time.
    public var multiple = true
    /// Hears how far the uploads are, for a button that shows it itself; nil:
    /// the app shows it over the tile.
    public var onProgress: (@MainActor @Sendable (XbinAttachProgress) -> Void)?
    /// Hears each file's answer as it comes; nil: they are returned at the end.
    public var onUploaded: (@MainActor @Sendable (XbinUpload) -> Void)?

    public static func == (a: XbinAttachRequest, b: XbinAttachRequest) -> Bool {
        a.key == b.key && a.method == b.method && a.path == b.path && a.accept == b.accept && a.from == b.from && a.multiple == b.multiple
    }

    public func hash(into h: inout Hasher) {
        h.combine(key)
        h.combine(method)
        h.combine(path)
        h.combine(accept)
        h.combine(from)
        h.combine(multiple)
    }
}

/// How far an attach request's uploads are.
public struct XbinAttachProgress: Sendable, Equatable {
    public var name: String
    /// Which of how many, from 0.
    public var index: Int
    public var count: Int
    /// Of this file, 0 to 1.
    public var fraction: Double

    public init(name: String, index: Int, count: Int, fraction: Double) {
        self.name = name
        self.index = index
        self.count = count
        self.fraction = fraction
    }

    /// Of them all, 0 to 1.
    public var whole: Double { count > 0 ? min(1, (Double(index) + min(1, max(0, fraction))) / Double(count)) : 0 }
}

/// One uploaded file: its name and the server's response, handed to the
/// tile as `uploaded {name, response}`.
public struct XbinUpload: Sendable, Equatable {
    public var name: String
    public var response: JSONValue

    public init(name: String, response: JSONValue) {
        self.name = name
        self.response = response
    }
}

/// How the tree is drawn.
public struct XbinRenderOptions: Sendable, Equatable {
    /// Draw open sheets as a card over the bottom of the view instead of
    /// presenting them — for snapshots and previews, which can't capture a
    /// modal presentation.
    public var inlineSheets: Bool
    /// Draw the tree as a tile's widget on a phone screen's card of this
    /// size (D125): the root fills the frame it is given — the card's
    /// content area, ``XbinWidgetMetrics`` — from the top leading corner,
    /// with no scroll view and no margins, and is clipped to it; controls
    /// are the regular size. Taps outside the widget's controls fall
    /// through to the card (which opens the tile).
    public var compact: CardSize?
    /// The tree is drawn inside the app's own `NavigationStack` (a tile's
    /// screen in a panel). A collapsed `split` then pushes its detail onto
    /// that stack instead of nesting a stack of its own — nested
    /// NavigationStacks share one bar and lose Back's state (D189).
    public var hostNavigation: Bool
    /// D350: a card of a mobile screen in this box — drawn as a widget is
    /// (``compact``, which it implies), its content inset 8 (the app's card
    /// body) instead of 10. ``XbinCardGrid`` gives the box.
    public var card: NativeCardBox?
    /// D350: the runtime is live. False for a kept copy (a card drawn from
    /// the app's cache while no runtime runs): every action runs and no JS
    /// handler is asked, and a valued control whose call fails goes back to
    /// its value.
    public var live: Bool
    /// D350: the clock a `time` reads (snapshots pin it); nil: the real one,
    /// redrawn as it moves.
    public var now: Date?
    /// D348: the tree is a kept copy drawn as a still picture while its
    /// runtime starts: what was in front, with no navigation of its own — a
    /// `split` draws its front column (both side by side at a regular
    /// width), a `nav` its top screen, and nothing is pushed or presented.
    /// A kept split's or nav's own stack, nested in the app's, pushed its
    /// kept screen onto the app's stack, where it stayed after the live view
    /// came: inert, without the panel's bar items (XbinDuoBarTests test05).
    public var still: Bool
    /// D419: a `map` is Apple Maps'. False draws its places on a plain plate,
    /// as the reference does: a process that is no app (the package's own
    /// snapshot run) dies of MapKit.
    public var maps = true

    public init(inlineSheets: Bool = false, compact: CardSize? = nil, hostNavigation: Bool = false,
                card: NativeCardBox? = nil, live: Bool = true, now: Date? = nil, still: Bool = false) {
        self.inlineSheets = inlineSheets
        self.compact = compact ?? card.map { $0.span <= 2 ? .small : .wide }
        self.hostNavigation = hostNavigation
        self.card = card
        self.live = live
        self.now = now
        self.still = still
    }
}

// MARK: - Renderer context (internal)

/// Everything a primitive view needs, shared through the environment.
@MainActor
final class XbinRenderContext {
    let model: XbinTreeModel
    let services: XbinServices
    /// What the view was last given (``XbinTreeView`` keeps it current: a
    /// card drawn from its kept copy becomes live in the same view, D350).
    var options: XbinRenderOptions
    /// The tile's images, loaded with its frame token and cached per tree.
    let images: XbinImages
    /// Which buttons have their keys on a hardware keyboard (button rev 6).
    let keys = ShortcutKeys()

    init(model: XbinTreeModel, services: XbinServices, options: XbinRenderOptions) {
        self.model = model
        self.services = services
        self.options = options
        images = XbinImages(load: services.imageData)
    }

    /// The user acted on `node` (see ``XbinTreeModel/emit(_:_:_:)``).
    func emit(_ node: XbinNode, _ type: String, _ payload: JSONValue = [:]) {
        _ = model.emit(node.key, type, payload)
    }

    /// A callback sending `type` on `node` — nil when the tile doesn't
    /// listen (so the component hides the affordance).
    func action(_ node: XbinNode, _ type: String) -> (@MainActor () -> Void)? {
        guard node.listens(to: type) else { return nil }
        return { [weak self] in self?.emit(node, type) }
    }

    /// A callback sending `type` on `node` with `payload(value)`; nil when
    /// the tile doesn't listen.
    func action<T>(_ node: XbinNode, _ type: String,
                   _ payload: @escaping @Sendable (T) -> JSONValue) -> (@MainActor (T) -> Void)? {
        guard node.listens(to: type) else { return nil }
        return { [weak self] value in self?.emit(node, type, payload(value)) }
    }

    /// A tap or a control's change on a node that may carry an `action`
    /// (D350, tree.md §14): the tile's handler wins while the runtime is
    /// live; otherwise the node's action runs — a call's `confirm` asked
    /// first, through the app's ``XbinServices/action``, the control busy
    /// meanwhile (`running`) — and a live runtime that listens hears
    /// `done`. A change of a controlled value is reported either way (the
    /// runtime's shadow stays true); a kept copy's control whose call fails
    /// goes back to its value.
    func act(_ node: XbinNode, _ type: String, _ payload: JSONValue = [:], confirm: ConfirmHost?,
             running: @escaping @MainActor (Bool) -> Void = { _ in }) {
        let raw = NativeAction.of(type: node.type, props: node.props.raw, payload: payload)
        let live = options.live
        guard let raw, !(node.listens(to: type) && live) else {
            emit(node, type, payload)
            return
        }
        // a control's new value; of a picker of several (rev 4) all of them
        let several = type == "select"
        let changed = type == "change" ? payload["value"] : several ? payload["values"] : nil
        let before = changed == nil ? nil : node.value(several ? "values" : "value")
        if changed != nil { emit(node, type, payload) }
        guard let run = services.action else { return }
        let index = payload["index"]?.intValue.map { Int($0) }
        let req = XbinActionRequest(key: node.key, type: node.type, action: raw,
                                    value: changed, index: index)
        let go: @MainActor () -> Void = { [weak self] in
            running(true)
            Task { @MainActor in
                let result = await run(req)
                running(false)
                guard let self, let result else { return }
                if live && node.listens(to: "done") { self.emit(node, "done", result.donePayload(index: node.type == "kv" ? index : nil)) }
                if !result.ok && !live, let before { self.model.revert(node.key, several ? "values" : "value", to: before) }
            }
        }
        // a call's confirmation (the app runs what was confirmed, nothing else)
        if let c = raw["call"]?["confirm"], case .object = c {
            confirm?.ask(ConfirmHost.Request(
                title: Props.text(c["title"]) ?? "", message: Props.text(c["message"]),
                label: Props.text(c["label"]) ?? node.props.nonEmpty("label") ?? "OK",
                destructive: c["destructive"]?.boolValue ?? false, action: go))
            return
        }
        go()
    }

    /// A tapped link in `node`'s text: the tile's `link` event, then the
    /// app's policy. A tapped highlight comes the same way (``MarkLook/url``)
    /// and is the tile's alone.
    func link(_ url: URL, in node: XbinNode) {
        if let id = MarkLook.id(of: url) { return emit(node, "highlight", ["id": .string(id)]) }
        if node.listens(to: "link") { emit(node, "link", ["href": .string(url.absoluteString)]) }
        services.openLink?(url)
    }
}

/// A binding whose getter and setter run on the main actor, where SwiftUI
/// calls them. Every binding the renderer makes goes through here, so the
/// views don't depend on how an SDK annotates `Binding(get:set:)`'s closures
/// (plain, `@Sendable` or `@isolated(any)`).
@MainActor
func mainBinding<V: Sendable>(get: @escaping @MainActor () -> V, set: @escaping @MainActor (V) -> Void) -> Binding<V> {
    Binding(get: { MainActor.assumeIsolated { get() } }, set: { value in MainActor.assumeIsolated { set(value) } })
}

/// Where a primitive is drawn — it decides how a button, a row or a picker
/// looks (the reference renderer's `cx.place`).
enum XbinPlacement: Sendable, Equatable {
    /// A free layout: a scroll screen, a stack, a sheet body.
    case free
    /// A row of a SwiftUI `List`/`Form` (a list or form screen).
    case list
    /// A cell of a card group outside a `List` (a section on a scroll screen).
    case card
    /// The navigation bar.
    case toolbar
    /// A transcript's children.
    case chat
    /// Inside a tool card (nested transcripts don't scroll).
    case toolcard
    /// Docked at the bottom of a screen (the composer).
    case dock
    /// A message's action buttons.
    case inlineActions
    /// A composer's suggestion chips.
    case chips
    /// A composer's own row of controls (composer rev 3).
    case controls
    /// A notice's or an empty state's buttons (rev 2, D419): plates of their
    /// own size, side by side.
    case banner
}

/// Navigation context: whether a screen is already inside a navigation
/// container, pushed, or in a sheet (title display rules), and whether the
/// container draws the screen's drawers over itself (a `nav`, or the
/// screen's own stack) so they cover its bar too.
struct XbinNavFlags: Sendable, Equatable {
    var inNavigation = false
    var pushed = false
    var inSheet = false
    var drawersHosted = false
    /// Another screen is pushed over this one: its bottom toolbar stays
    /// down (iOS kept a covered screen's bottom bar up over the pushed one).
    var covered = false
    /// In a tab of a tile's own bar of tabs, on the app's stack: its bar is
    /// said for it (``TabScreenBar``).
    var inTab = false
}

private struct ContextKey: EnvironmentKey {
    static let defaultValue: XbinRenderContext? = nil
}

private struct PlacementKey: EnvironmentKey {
    static let defaultValue: XbinPlacement = .free
}

private struct NavFlagsKey: EnvironmentKey {
    static let defaultValue = XbinNavFlags()
}

private struct ConfirmKey: EnvironmentKey {
    static let defaultValue: ConfirmHost? = nil
}

private struct ImagesKey: EnvironmentKey {
    static let defaultValue: XbinImages? = nil
}

private struct TabBarKey: EnvironmentKey {
    static let defaultValue = false
}

private struct CompactKey: EnvironmentKey {
    static let defaultValue: CardSize? = nil
}

private struct InHStackKey: EnvironmentKey {
    static let defaultValue = false
}

private struct FillsKey: EnvironmentKey {
    static let defaultValue = false
}

private struct RowAloneKey: EnvironmentKey {
    static let defaultValue = false
}

private struct BleedKey: EnvironmentKey {
    static let defaultValue: CGFloat = 0
}

private struct InFrontKey: EnvironmentKey {
    static let defaultValue = true
}

private struct OffstageKey: EnvironmentKey {
    static let defaultValue = false
}

private struct LayerKey: EnvironmentKey {
    static let defaultValue = 0
}

private struct ListLeadKey: EnvironmentKey {
    static var defaultValue: XbinNode? { nil }
}

private struct SplitSheetsKey: EnvironmentKey {
    static let defaultValue = false
}

private struct PushedChromeKey: EnvironmentKey {
    static let defaultValue: XbinPushedChrome? = nil
}

/// What the host adds to each screen the tree pushes onto the host's own
/// stack (``XbinRenderOptions/hostNavigation``: a collapsed `split`'s
/// detail, a hosted `nav`'s screens; a `nav`'s next screen, not in a sheet)
/// — the app: its bar's standing items, the workspace agent's button and,
/// where there is room, the workspace switcher, which a pushed screen
/// otherwise lacks (a destination has only its own toolbar; on an iPhone
/// Duo its vertical bar held a lone Back, 2026-11-30). Set it on the host's
/// NavigationStack: a destination takes its environment from there.
public struct XbinPushedChrome: Sendable {
    public let apply: @MainActor @Sendable (AnyView) -> AnyView
    public init(_ apply: @escaping @MainActor @Sendable (AnyView) -> AnyView) { self.apply = apply }
}

/// Applies the host's ``XbinPushedChrome`` to a pushed screen, if any —
/// never in a sheet (`active` false): a sheet's bar is its own.
struct PushedChrome: ViewModifier {
    var active = true
    @Environment(\.xbinPushedChrome) private var chrome

    func body(content: Content) -> some View {
        if active, let chrome { chrome.apply(AnyView(content)) } else { content }
    }
}

/// The host's own menu for the tile — the app's ⋯ on a tile's panel:
/// Reload, Open as web page, Sessions & tools, New session… — offered to
/// the tree's first screen. When that screen has a ⋯ of its own in the bar,
/// the items go at the end of it, a section of their own, and `merged`
/// says so (the host then leaves its own ⋯ out); `merged(false)` when it
/// has none. Two ⋯ side by side, with the way back, the switcher, the
/// screen's own button and the workspace agent's, left a phone's bar no
/// room and it dropped the screen's title (the agent template's list,
/// 2026-12-01). Only the screen at the root of the host's stack — not one
/// pushed over it, not one in a sheet — and only its first toolbar menu;
/// of a split's two columns the list's, while it shows and has a ⋯.
/// Set it on the ``XbinTreeView``; a host that keeps its ⋯ sets none.
public struct XbinHostMenu: @unchecked Sendable {
    public struct Item: Identifiable {
        public let title: String
        public let systemImage: String
        public let action: @MainActor () -> Void
        public var id: String { title }

        public init(_ title: String, systemImage: String, action: @escaping @MainActor () -> Void) {
            self.title = title
            self.systemImage = systemImage
            self.action = action
        }
    }

    public let items: [Item]
    /// Whether the root screen holds the items (on its appearance, and
    /// whenever that changes).
    public let merged: @MainActor (Bool) -> Void

    public init(items: [Item], merged: @escaping @MainActor (Bool) -> Void) {
        self.items = items
        self.merged = merged
    }
}

/// A view the host lays behind a screen of a split column's `nav`, to take the
/// left-edge swipe as Back while `armed` (that nav is no `UINavigationController`).
public struct XbinEdgeBack {
    public let install: @MainActor (_ armed: Bool, _ pop: @escaping @MainActor () -> Void) -> AnyView
    public init(_ install: @escaping @MainActor (_ armed: Bool, _ pop: @escaping @MainActor () -> Void) -> AnyView) { self.install = install }
}

private struct EdgeBackKey: EnvironmentKey {
    static var defaultValue: XbinEdgeBack? { nil }
}

extension EnvironmentValues {
    public var xbinEdgeBack: XbinEdgeBack? {
        get { self[EdgeBackKey.self] }
        set { self[EdgeBackKey.self] = newValue }
    }
}

private struct HostMenuKey: EnvironmentKey {
    static var defaultValue: XbinHostMenu? { nil }
}

/// The host's items for this one menu (the root screen's first in its bar).
private struct HostMenuHereKey: EnvironmentKey {
    static var defaultValue: XbinHostMenu? { nil }
}

extension EnvironmentValues {
    /// The host's own menu, for the tree's first screen to take into its ⋯
    /// (``XbinHostMenu``).
    public var xbinHostMenu: XbinHostMenu? {
        get { self[HostMenuKey.self] }
        set { self[HostMenuKey.self] = newValue }
    }

    var xbinHostMenuHere: XbinHostMenu? {
        get { self[HostMenuHereKey.self] }
        set { self[HostMenuHereKey.self] = newValue }
    }
}

extension EnvironmentValues {
    var xbin: XbinRenderContext? {
        get { self[ContextKey.self] }
        set { self[ContextKey.self] = newValue }
    }

    var xbinPlacement: XbinPlacement {
        get { self[PlacementKey.self] }
        set { self[PlacementKey.self] = newValue }
    }

    var xbinNav: XbinNavFlags {
        get { self[NavFlagsKey.self] }
        set { self[NavFlagsKey.self] = newValue }
    }

    var xbinConfirm: ConfirmHost? {
        get { self[ConfirmKey.self] }
        set { self[ConfirmKey.self] = newValue }
    }

    /// The host's items for the screens the tree pushes onto its stack
    /// (``XbinPushedChrome``).
    public var xbinPushedChrome: XbinPushedChrome? {
        get { self[PushedChromeKey.self] }
        set { self[PushedChromeKey.self] = newValue }
    }

    /// The images of the tree (``XbinImages``): message thumbnails and
    /// `image` elements load through it. ``XbinTreeView`` sets it from
    /// ``XbinServices/imageData``; the app's own screens (the agent
    /// transcript) may set one to get thumbnails in ``MessageView``.
    public var xbinImages: XbinImages? {
        get { self[ImagesKey.self] }
        set { self[ImagesKey.self] = newValue }
    }

    /// Inside a bar-style `tabs` pane: the floating tab bar covers the
    /// bottom of the content.
    var xbinInTabBar: Bool {
        get { self[TabBarKey.self] }
        set { self[TabBarKey.self] = newValue }
    }

    /// Drawn as a widget on a card of this size (``XbinRenderOptions/compact``).
    var xbinCompact: CardSize? {
        get { self[CompactKey.self] }
        set { self[CompactKey.self] = newValue }
    }

    /// A child of a horizontal `stack` (a widget's controls then keep
    /// their size instead of filling the line).
    var xbinInHStack: Bool {
        get { self[InHStackKey.self] }
        set { self[InHStackKey.self] = newValue }
    }

    /// This row is its section's only one (``ListGroupRows``).
    var xbinRowAlone: Bool {
        get { self[RowAloneKey.self] }
        set { self[RowAloneKey.self] = newValue }
    }

    /// This element has the screen to itself (``ScreenLayout/fillTerminal``).
    var xbinFills: Bool {
        get { self[FillsKey.self] }
        set { self[FillsKey.self] = newValue }
    }

    /// The margin between this content and the screen's edges, which what
    /// scrolls sideways runs over (``SidewaysScroll``, D419); 0 where it is
    /// inside something else.
    var xbinBleed: CGFloat {
        get { self[BleedKey.self] }
        set { self[BleedKey.self] = newValue }
    }

    /// The host has this tree in front (the app: its panel, not one kept
    /// aside): only then do its buttons have their keys. Set it on the
    /// ``XbinTreeView``.
    public var xbinInFront: Bool {
        get { self[InFrontKey.self] }
        set { self[InFrontKey.self] = newValue }
    }

    /// Built but out of sight: a pager's page beside the one in front.
    var xbinOffstage: Bool {
        get { self[OffstageKey.self] }
        set { self[OffstageKey.self] = newValue }
    }

    /// How many sheets and drawers of the tree this content stands on.
    var xbinLayer: Int {
        get { self[LayerKey.self] }
        set { self[LayerKey.self] = newValue }
    }

    /// A list screen's filters (``ScreenLayout/leadChips``), drawn by the
    /// list as its first line (``ListLead``) where the list is the screen.
    var xbinListLead: XbinNode? {
        get { self[ListLeadKey.self] }
        set { self[ListLeadKey.self] = newValue }
    }

    /// The `split`, the tabs or the `nav` drawn here present the tree's top-level sheets
    /// (``TopLevelView``): in the app's stack, from the screen in front
    /// (``SplitSheets``).
    var xbinSplitSheets: Bool {
        get { self[SplitSheetsKey.self] }
        set { self[SplitSheetsKey.self] = newValue }
    }
}

// MARK: - Confirmation dialogs

/// A button's `confirm` (§8.3): the confirmation dialog shown before its
/// tap. One host per presentation level (the tree's root and each sheet),
/// so a button in a menu, a swipe action or a toolbar can ask for one.
@MainActor
@Observable
final class ConfirmHost {
    struct Request: Identifiable {
        let id = UUID()
        let title: String
        let message: String?
        let label: String
        let destructive: Bool
        let action: @MainActor () -> Void
    }

    var pending: Request?

    func ask(_ request: Request) { pending = request }
}

/// Installs a ``ConfirmHost`` and its dialog. What asks through it is a row's
/// swipe or a menu, gone by then: with width (an iPad) the dialog is a bubble
/// at the view it is on, here the whole screen, and pointed at nothing in the
/// middle of its top edge. There it is an alert.
struct ConfirmHostModifier: ViewModifier {
    @State private var host = ConfirmHost()
    @Environment(\.horizontalSizeClass) private var width

    func body(content: Content) -> some View {
        content.environment(\.xbinConfirm, host).modifier(ConfirmDialog(host: host, central: width == .regular))
    }
}

/// A button's own question, at the button (nil: it has none).
struct AsksHere: ViewModifier {
    let host: ConfirmHost?

    func body(content: Content) -> some View {
        if let host { content.modifier(ConfirmDialog(host: host)) } else { content }
    }
}

/// The dialog of a ``ConfirmHost``, from the view it is on.
struct ConfirmDialog: ViewModifier {
    let host: ConfirmHost
    /// As an alert, in the middle of the screen.
    var central = false

    func body(content: Content) -> some View {
        let title = host.pending?.title ?? ""
        content
            .confirmationDialog(title, isPresented: showing(!central), titleVisibility: title.isEmpty ? .hidden : .visible,
                                presenting: host.pending) { request in
                choices(request)
            } message: { request in
                if let m = request.message { Text(verbatim: m) }
            }
            .alert(title, isPresented: showing(central), presenting: host.pending) { request in
                choices(request)
            } message: { request in
                if let m = request.message { Text(verbatim: m) }
            }
    }

    private func showing(_ mine: Bool) -> Binding<Bool> {
        mainBinding(
            get: { mine && host.pending != nil },
            set: { if mine, !$0 { host.pending = nil } }
        )
    }

    @ViewBuilder private func choices(_ request: ConfirmHost.Request) -> some View {
        Button(request.label, role: request.destructive ? .destructive : nil) { request.action() }
        Button("Cancel", role: .cancel) {}
    }
}
/// A message's Copy as Markdown: its Markdown source on the pasteboard as
/// plain text, one flavour only — so a paste anywhere, a rich editor too, is
/// the markdown the model or the person wrote, never a rendering of it (the
/// web's chat/copy.js). Before 2026-12-16 it also put HTML (#34).
public enum XbinPasteboard {
    @MainActor public static func copyMarkdown(_ source: String) {
        UIPasteboard.general.setItems([["public.utf8-plain-text": source]]) // UTType.utf8PlainText, nothing else
    }
}

#endif
