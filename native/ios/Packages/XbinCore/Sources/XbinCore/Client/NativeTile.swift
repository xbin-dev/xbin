import Foundation

// A native tile's life in the app (plans/native.md §7.2, §7.6; native/spec/
// tree.md): the hidden runtime document loads and the tile mounts a tree;
// a slow one is "stuck" (the person may open the web page, D348), a
// network failure keeps what the device has with Retry, and only a hard
// failure falls back to the web tile with a quiet banner. The WebKit side
// is app code; the decisions are here.

/// A native view drawn inside the app's own navigation stack (D189): what
/// its screen's appear and disappear mean.
public enum NativeHostedStack {
    /// The deep link to hand the runtime when the tile's screen (re)appears:
    /// the screen's `fragment` the first time, and again only when it
    /// changed — coming back from a page the tile pushed must not re-open
    /// the link the user has since navigated away from.
    public static func fragment(_ fragment: String?, handled: String?) -> String? {
        guard let fragment, !fragment.isEmpty, fragment != handled else { return nil }
        return fragment
    }
}

/// Loading → live; → unreachable (a network failure: what the device
/// kept, with Retry); → the web tile only for a hard failure (D348).
///
/// **Slowness never opens the web page by itself.** A tile with nothing to
/// show after ``stuckAfter`` (``stuckAfterWithKept`` while a kept copy is
/// shown) is *stuck*: the panel says "Still loading", why when it knows
/// (``NativeStuckReason``), and offers the web page for this visit — the
/// person decides. What still opens the web page with its banner: a module
/// that fails to load, a tree that needs what this app lacks, a bad patch,
/// the runtime crashing again after a restart, the runtime document refused
/// (an HTTP error), native views switched off.
public struct NativeTileLifecycle: Sendable, Equatable {
    /// Nothing to show this long after the open: stuck.
    public static let stuckAfter: TimeInterval = 6
    /// …this long while a kept copy is shown (it shows something).
    public static let stuckAfterWithKept: TimeInterval = 12
    /// The runtime's WebKit process may die this many times in one open
    /// before the web page opens: the first is restarted.
    public static let crashLimit = 2

    public enum Fallback: Sendable, Equatable {
        /// The runtime document was refused (an HTTP error, a bad URL).
        case loadFailed(String)
        /// The WebKit process for the runtime died again after a restart.
        case crashed
        /// The store failed (a bad patch, a fatal runtime error, a module
        /// that failed to load, an unsupported primitive).
        case store(TreeStoreFailure)
        /// The remote kill switch, or an xbind without runtime documents.
        case disabled

        /// The banner over the web tile.
        public var banner: String {
            switch self {
            case .loadFailed(let m): return "The native view couldn't load (\(m)) — showing the web page."
            case .crashed: return "The native view stopped — showing the web page."
            case .store(let f):
                if case .runtime(let e) = f, e.kind == "unsupported" {
                    return "Update the app for this tile's native view — showing the web page."
                }
                if case .unsupportedVersion = f { return "Update the app for this tile's native view — showing the web page." }
                return "The native view hit an error — showing the web page."
            case .disabled: return "Native views are off — showing the web page."
            }
        }
    }

    public enum Phase: Sendable, Equatable {
        case idle
        case loading(since: Date)
        case live
        /// The way to the workspace failed (offline, a tunnel that can't
        /// come up): what the device kept stays, with Retry. Not a fallback:
        /// the web page would fail the same way.
        case unreachable(String)
        case fallback(Fallback)
    }

    public private(set) var phase: Phase = .idle
    /// The runtime document finished loading.
    public private(set) var documentLoaded = false
    /// When this open began (a restart after a crash keeps it; Retry and a
    /// reload start a new one).
    public private(set) var openedAt: Date?
    /// The WebKit process deaths in this open.
    public private(set) var crashes = 0

    public init() {}

    /// The runtime document is being loaded (an open, a reload, Retry, a
    /// restart after a crash).
    public mutating func start(at now: Date) {
        if case .fallback = phase { return }
        phase = .loading(since: now)
        documentLoaded = false
        if openedAt == nil { openedAt = now }
    }

    /// The runtime document loaded.
    public mutating func loaded(at now: Date) {
        guard case .loading = phase else { return }
        documentLoaded = true
    }

    /// The store mounted a tree.
    public mutating func mounted() {
        switch phase {
        case .loading, .idle, .unreachable: phase = .live
        default: break
        }
    }

    /// When the open counts as stuck, if it is still loading.
    public func stuckAt(keptShown: Bool) -> Date? {
        guard case .loading = phase, let o = openedAt else { return nil }
        return o.addingTimeInterval(keptShown ? Self.stuckAfterWithKept : Self.stuckAfter)
    }

    /// Loading for too long with nothing (new) to show.
    public func isStuck(at now: Date, keptShown: Bool) -> Bool {
        guard let d = stuckAt(keptShown: keptShown) else { return false }
        return now >= d
    }

    /// Seconds since the open (the stuck bar's "Waiting for the workspace").
    public func waited(at now: Date) -> TimeInterval { openedAt.map { max(0, now.timeIntervalSince($0)) } ?? 0 }

    /// The runtime document's load failed: a network failure is
    /// ``Phase/unreachable(_:)``; anything else falls back.
    public mutating func loadFailed(_ why: String, network: Bool) {
        if case .fallback = phase { return }
        if network {
            if phase != .live { phase = .unreachable(why) }
        } else {
            phase = .fallback(.loadFailed(why))
        }
    }

    /// The WebKit process died: true to restart it, false when it fell
    /// back (the limit).
    public mutating func crashed() -> Bool {
        if case .fallback = phase { return false }
        crashes += 1
        if crashes >= Self.crashLimit {
            phase = .fallback(.crashed)
            return false
        }
        return true
    }

    /// Retry (after unreachable), or a reload: a new open.
    public mutating func reopen() {
        if case .fallback = phase { return }
        openedAt = nil
        crashes = 0
        phase = .idle
        documentLoaded = false
    }

    public mutating func fail(_ why: Fallback) {
        if case .fallback = phase { return }
        phase = .fallback(why)
    }

    public var isFallback: Bool { if case .fallback = phase { return true } else { return false } }
    public var fallback: Fallback? { if case .fallback(let f) = phase { return f } else { return nil } }
    public var isLoading: Bool { if case .loading = phase { return true } else { return false } }
    public var unreachable: String? { if case .unreachable(let w) = phase { return w } else { return nil } }
}

/// Why a native tile is still loading (D348), in the stuck bar's words —
/// the first that applies: offline; its code downloading; its backend
/// being built or starting; the runtime document not loaded yet; else the
/// tile hasn't drawn.
public enum NativeStuckReason: Sendable, Equatable {
    case offline
    case downloadingCode(done: Int, total: Int)
    case backendBuilding
    case backendStarting
    case waitingForWorkspace(seconds: Int)
    case notDrawnYet

    public static func pick(online: Bool, documentLoaded: Bool, waited: TimeInterval,
                            download: PackLibrary.Progress?, build: AppEvent.BuildPhase?) -> NativeStuckReason {
        if !online { return .offline }
        if let d = download, d.total > 0 { return .downloadingCode(done: d.done, total: d.total) }
        if build == .start { return .backendBuilding }
        if build == .starting { return .backendStarting }
        if !documentLoaded { return .waitingForWorkspace(seconds: Int(waited.rounded(.down))) }
        return .notDrawnYet
    }

    public var words: String {
        switch self {
        case .offline: return "Offline"
        case .downloadingCode(let d, let t): return "Downloading code: \(d) of \(t) files"
        case .backendBuilding: return "Its backend is being built"
        case .backendStarting: return "Its backend is starting"
        case .waitingForWorkspace(let s): return "Waiting for the workspace (\(s) s)"
        case .notDrawnYet: return "The tile hasn't drawn yet"
        }
    }
}

/// What the app does with a runtime's `{op:"call"}` (tree.md §5 `call`).
/// None of these is a device API: each acts on data the tile hands over.
public enum NativeCallAction: Sendable, Equatable {
    /// Put text on the clipboard; resolve `true`.
    case copy(String)
    /// The share sheet; resolve `true` shared / `false` dismissed. `file` is
    /// a path of the tile's — relative, or its own `/c/<self>/…` or
    /// `/api/<self>/…` — the app downloads with the frame token
    /// (``TileResource/assetPath(_:tile:known:)`` decides whose it is).
    case share(text: String?, url: URL?, file: String?)
    /// Hand a page, a draft, a number or a message to the system (D420,
    /// ``NativeLink/checkOpen(_:)``); resolve whether it was opened.
    case open(URL)
    /// Reject with this message.
    case refuse(String)

    public static func decide(_ call: BridgeCall, canOpenLinks: Bool) -> NativeCallAction {
        switch call.what {
        case "copy":
            guard let t = call.stringArgument("text") else { return .refuse("copy: no text") }
            return .copy(String(t.prefix(1 << 20)))
        case "share":
            let text = call.argument("text")?.stringValue
            let url = call.argument("url")?.stringValue.flatMap(httpsURL)
            let file = call.argument("file")?.stringValue.flatMap(tileRelativeFile)
            if text == nil, url == nil, file == nil { return .refuse("share: nothing to share") }
            return .share(text: text, url: url, file: file)
        case "open":
            guard canOpenLinks else { return .refuse("open: this tile may not open links (cap:open-links)") }
            guard let s = call.stringArgument("url") else { return .refuse("open: no URL") }
            switch NativeLink.checkOpen(s).flatMap({ $0.open(canOpenLinks: true) }) {
            case .success(let u): return .open(u)
            case .failure(let e): return .refuse("open: \(e.reason)")
            }
        default:
            return .refuse("\(call.what): not supported by this app")
        }
    }

    static func httpsURL(_ s: String) -> URL? {
        guard let u = URL(string: s), u.scheme?.lowercased() == "https", u.host != nil else { return nil }
        return u
    }

    /// A file of the tile's to share: a path, relative to the tile or
    /// absolute — no scheme, no host (`//`), no `..` in the path. Whether
    /// an absolute one is the tile's own (`/c/<self>/…`, `/api/<self>/…`)
    /// is ``TileResource/assetPath(_:tile:known:)``'s to say when the app
    /// fetches it, as for an image `src`. Absolute paths were refused here
    /// before (D208) — and every Share / export of the agent template
    /// passes its API's (`/api/<self>/runs/…`), so the app refused them all
    /// ("share: nothing to share").
    static func tileRelativeFile(_ s: String) -> String? {
        let t = s.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty, !t.hasPrefix("//"), !t.contains("://"), !t.hasPrefix("data:") else { return nil }
        let path = t.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false).first ?? ""
        guard !path.split(separator: "/").contains(where: { $0 == ".." || $0.lowercased() == "%2e%2e" }) else { return nil }
        return t
    }
}

/// Saved runtime state (`{op:"state"}`), ≤ 64 KiB per tile per workspace.
public enum NativeStateBlob {
    public static let maxBytes = 64 * 1024

    /// The blob to keep, or nil when it is too big (the old one stays).
    public static func accept(_ v: JSONValue) -> JSONValue? {
        v.jsonData.count <= maxBytes ? v : nil
    }
}
