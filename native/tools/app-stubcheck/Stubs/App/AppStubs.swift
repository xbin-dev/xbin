// Stand-ins for the app types the checked files use from files this tool
// does not compile (run.sh says which): the rest of Tiles/, Terminal/,
// Push/, Shared/, the three Model/Shell files that need Apple-only
// frameworks (AppTransport, DeviceKeys, ScannerAndSSO) and
// Model/TunnelPairing.swift (CryptoKit; app-check runs it on Linux). Signatures as
// the real declarations have them; bodies are placeholders.
import Observation
import SwiftUI
import UIKit
import WebKit
import XbinAgent
import XbinCore
import XbinRendererCheck
import XbinRendererModel
import XbinTerm

// Model/AppTransport.swift, Model/DeviceKeys.swift, Shared/Keychain.swift
final class AppTransport: APITransport, @unchecked Sendable {
    static let shared = AppTransport()
    private(set) var session: URLSession! = URLSession(configuration: .ephemeral)
    func send(_ r: APIRequest, to origin: ServerOrigin) async throws -> APIResponse { APIResponse(status: 200) }
    func stream(_ request: URLRequest, allowRedirect: @escaping @Sendable (URL) -> URL?,
                onResponse: @escaping @Sendable (HTTPURLResponse) -> Void,
                onData: @escaping @Sendable (Data) -> Void,
                onDone: @escaping @Sendable ((any Error)?) -> Void) -> StreamingLoad { StreamingLoad() }
    func stream(after prepare: @escaping @Sendable () async throws -> URLRequest,
                allowRedirect: @escaping @Sendable (URL) -> URL?,
                onResponse: @escaping @Sendable (HTTPURLResponse) -> Void,
                onData: @escaping @Sendable (Data) -> Void,
                onDone: @escaping @Sendable ((any Error)?) -> Void) -> StreamingLoad { StreamingLoad() }
}
final class StreamingLoad: @unchecked Sendable {
    func cancel() {}
}
struct AgentSessionTransport: AgentTransport {
    let auth: WorkspaceAuth
    let transport: any WorkspaceTransport
    func send(_ request: HTTPRequest) async throws -> HTTPResponse { HTTPResponse(status: 200) }
    func stream(_ request: HTTPRequest) async throws -> AsyncThrowingStream<Data, any Error> { throw URLError(.badURL) }
}
struct EnclaveKeyStore: DeviceKeyStore {
    func createKey(workspace: String) async throws -> Data { Data() }
    func hasKey(workspace: String) async -> Bool { false }
    func sign(_ message: Data, workspace: String, reason: String) async throws -> DeviceSignature { DeviceSignature(p256: Data()) }
    func deleteKey(workspace: String) async {}
}
enum Keychain {
    enum Accessibility { case whenUnlockedThisDevice, afterFirstUnlockThisDevice }
    static func read(service: String, account: String, group: String? = nil) -> Data? { nil }
    @discardableResult
    static func write(_ d: Data, service: String, account: String, group: String? = nil,
                      accessibility: Accessibility = .whenUnlockedThisDevice) -> Bool { true }
    static func delete(service: String, account: String, group: String? = nil) {}
    static func accounts(service: String) -> [String] { [] }
}

// Model/TunnelPairing.swift (CryptoKit; compiled and run by native/tools/app-check)
protocol TunnelVault: Sendable {
    func load(workspace: String) async -> TunnelSecrets?
    func save(_ secrets: TunnelSecrets, workspace: String) async
    func delete(workspace: String) async
}
struct PairedWorkspace: Sendable {
    let record: WorkspaceRecord
    let session: SessionCredential
}
typealias TunnelSignInTransport = @Sendable (WorkspaceRecord, TunnelSecrets) async throws -> any APITransport
struct TunnelPairer: Sendable {
    let keys: any DeviceKeyStore
    let vault: any TunnelVault
    let dialer: any TunnelDialer
    let signInTransport: TunnelSignInTransport
    let clientHeader: String
    let platform: String
    var timeout: TimeInterval = 7 * 60
    var gate: SignInGate?
    func pair(_ link: TunnelLink, deviceName: String, workspaceID id: String = UUID().uuidString.lowercased(),
              onCode: @escaping @Sendable (_ code: String, _ expires: Date?) async -> Void,
              onSigningIn: @escaping @Sendable () async -> Void = {},
              onConnected: @escaping @Sendable () async -> Void = {}) async throws -> PairedWorkspace {
        throw PairingFailure.timedOut
    }
}
struct TunnelUpgrader: Sendable {
    let vault: any TunnelVault
    enum Outcome: Sendable, Equatable {
        case upgraded(TunnelInfo)
        case notNow(String)
    }
    func upgrade(_ record: WorkspaceRecord,
                 send: @Sendable (APIRequest) async throws -> APIResponse) async -> Outcome { .notNow("") }
}

// Model/LoopbackForwarder.swift (Network.framework), Model/TunnelEndpoint.swift (IrohLib) — D204
protocol ForwardUpstream: Sendable {
    func splice(with local: any ByteStream) async
}
final class LoopbackForwarder: @unchecked Sendable {
    typealias Connect = @Sendable () async throws -> any ForwardUpstream
    init(connect: @escaping Connect, onFailure: @escaping @Sendable (String) -> Void = { _ in }) {}
    func start(port: Int) async throws -> Int { port }
    func stop() {}
    var isListening: Bool { false }
    func emulateReclaim() {}
}
struct TCPUpstream: ForwardUpstream {
    static func open(host: String, port: Int) async throws -> TCPUpstream { TCPUpstream() }
    func splice(with local: any ByteStream) async {}
}
final class TunnelPathWatch: @unchecked Sendable {
    init(changed: @escaping @MainActor @Sendable (Bool) -> Void) {}
    func stop() {}
}
struct IrohTunnelDialer: TunnelDialer {
    func connect(irohSecret: Data, ticket: String, relayToken: String?, alpn: String) async throws -> any TunnelConnection {
        throw URLError(.badURL)
    }
}

// Shared/NoiseTunnel.swift (CryptoKit; app-check runs it)
struct NoiseChannel: Sendable {}
enum NoiseTunnel {
    static func openTunnel(_ stream: any ByteStream, secrets: TunnelSecrets, serverEndpoint: Data,
                           deviceEndpoint: Data) async throws -> NoiseChannel { NoiseChannel() }
    static func probe(_ stream: any ByteStream, secrets: TunnelSecrets, serverEndpoint: Data, deviceEndpoint: Data,
                      host: String) async throws -> Int { 200 }
}
enum TunnelSplice {
    static func run(plain: any ByteStream, channel: NoiseChannel) async throws {}
}

// XbinApp.swift
enum AppLock { static func unlock(reason: String) async -> Bool { true } }

// Push/
@MainActor final class PushManager {
    static let shared = PushManager()
    var relay: URL? { nil }
    func workspaceAdded(_ w: WorkspaceModel) {}
    func workspaceRemoved(_ w: WorkspaceModel) async {}
    func maintainAll() async {}
    func start() async {}
    func sendTest(_ w: WorkspaceModel, held: @escaping (String) -> String? = { _ in nil }) async -> PushTestAnswer {
        PushTestAnswer(words: "", sent: false)
    }
    func clearDelivered(workspace: String, link: String) {}
    // the diagnostics (D394): Push/PushManager.swift, Push/PushDiagnostics.swift
    private(set) var apnsToken: String?
    func state(_ ws: String) -> PushState { PushState() }
    func look(_ ws: String) -> APIRequest { PushAPI.look(secrets: []) }
    func deviceID(_ w: WorkspaceModel) -> String { "" }
    var relayHost: String { "" }
    var relayOrigin: String? { nil }
    @discardableResult func readPermission() async -> PushPermission { PushPermission(status: .authorized) }
    func cameToFront() async {}
    func receivedLog() -> [PushReceipt] { [] }
    func registerAgain(_ w: WorkspaceModel) async {}
}
@MainActor final class LiveActivities {
    static let shared = LiveActivities()
    static var enabled: Bool { get { true } set {} }
    static var pushToStart: Bool { get { true } set {} }
    func start() {}
    func follow(_ feed: AgentSessionFeed, in w: WorkspaceModel, name: String = "") -> Task<Void, Never> { Task {} }
    func observe(_ t: AgentWindow, session: String, workspace: String, name: String = "") {}
    func endAll() {}
    func workspaceRemoved(_ id: String) {}
}
// the workspace agent's notifications and card (D241)
@MainActor final class AgentNotifications {
    static let shared = AgentNotifications()
    func prefs(_ w: WorkspaceModel) -> AgentNotifyPrefs { AgentNotifyPrefs() }
    func setPrefs(_ p: AgentNotifyPrefs, for w: WorkspaceModel) {}
    func placeOf(_ r: DelegateRequest, in w: WorkspaceModel) async -> String { "" }
    func sweep(_ w: WorkspaceModel) async {}
    func seen(conversation: String, in w: WorkspaceModel) {}
    func updateBadge() {}
    func scheduleRefresh() {}
}
// the notification inbox on the phone (D347)
@MainActor final class InboxNotifications {
    static let shared = InboxNotifications()
    func sweep(_ w: WorkspaceModel) async {}
    func badge(_ w: WorkspaceModel) -> Int? { 0 }
    func probe() async -> String { "" }
    // what the person put away on the phone (D438)
    func compare() async {}
    func putAwayHere(_ rows: [String: Int], in w: WorkspaceModel) async {}
}
final class PhoneAlerts: @unchecked Sendable {
    static let shared = PhoneAlerts()
    @discardableResult func with<T>(_ f: (inout AlertLedger) -> T) -> T? { nil }
}
// Shared/
enum NoticePictures { static func decode(_ d: Data) -> CGImage? { nil } }
@MainActor final class AgentLiveActivity {
    static let shared = AgentLiveActivity()
    func observe(_ w: WorkspaceModel) {}
    func end(workspace id: String) {}
}

// Terminal/
struct TerminalScreen: View {
    let workspace: WorkspaceModel
    let cwd: String
    var sessionID: String?
    var initialInput: String?
    var onExit: (() -> Void)?
    var newSession: TermNewSession?
    var body: some View { EmptyView() }
}
struct TerminalKeyboardSettingsView: View {
    var body: some View { EmptyView() }
}

// Tiles/Widgets/RuntimePool.swift
@MainActor final class NativeRuntimePool {
    static let shared = NativeRuntimePool()
    func forget(workspace id: String) {}
    func runtime(_ workspace: WorkspaceModel, _ tile: String) -> NativeTileRuntime? { nil }
    func isOpen(_ rt: NativeTileRuntime) -> Bool { false }
    func isCardShown(_ rt: NativeTileRuntime) -> Bool { false }
    func widgets(_ workspace: WorkspaceModel) -> WidgetCache { WidgetCache() }
    func show(_ workspace: WorkspaceModel, _ tile: TileInfo, size: CardSize, box: NativeCardBox? = nil) {}
    func refresh(_ workspace: WorkspaceModel, _ tile: TileInfo, size: CardSize, box: NativeCardBox) {}
    func refreshCard(_ workspace: WorkspaceModel, _ tile: TileInfo) {}
    func pullToRefresh(_ workspace: WorkspaceModel, tiles: [String]) {}
    func hide(_ workspace: WorkspaceModel, _ tile: String) {}
    func resize(_ workspace: WorkspaceModel, _ tile: String, size: CardSize, box: NativeCardBox? = nil) {}
    func tileChanged(_ workspace: WorkspaceModel, _ tile: String, keys: [String]) {}
}
@MainActor final class WidgetCache {
    func snapshot(_ tile: String, size: CardSize) -> WidgetStore.Snapshot? { nil }
    func screen(_ tile: String, route: String) -> WidgetStore.Snapshot? { nil }
    func remove(_ tile: String) {}
    func usesReady(_ tile: String) -> Bool { false }
    func shouldProbe(_ tile: String) -> Bool { true }
    func forgetReady(_ tile: String) {}
    func lastSize(_ tile: String) -> CardSize? { nil }
}

// Tiles/NativeTile.swift (what TileCard reads of a live runtime, and TileCalls of the one that asks)
@MainActor final class NativeTileRuntime {
    let workspace: WorkspaceModel
    let tile: TileInfo
    let hatches: TileHatches
    let calls = TileCalls()
    let dictation = TileDictation(inFront: { false })
    var title: String?
    var isAgent: Bool { false }
    private(set) var visible: Bool?
    init(workspace: WorkspaceModel, tile: TileInfo) { self.workspace = workspace; self.tile = tile; hatches = TileHatches(workspace: workspace, tile: tile) }
    let webView = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
    let store = TreeStore()
    let widgetModel = XbinTreeModel(store: TreeStore())
    private(set) var stopped = false
    var widgetServices: XbinServices { XbinServices() }
    var lifecycle = NativeTileLifecycle()
    var widgetCardState: NativeCardState?
    var liveMark: String?
    var widgetReady = false
    func retry() {}
    func call(_ c: RuntimeCall) {}
}

// Tiles/TileScan.swift (VisionKit), Tiles/TileEventSheet.swift (EventKitUI): D422
@MainActor enum TileScan {
    struct Code { var text: String; var format: String }
    static var available: Bool { false }
    static func present(for tile: String, over top: UIViewController, done: @escaping @MainActor (Code?) -> Void) -> UIViewController { top }
}
@MainActor enum TileEventSheet {
    static func present(_ e: NativeEvent, over top: UIViewController, done: @escaping @MainActor (Bool) -> Void) -> UIViewController { top }
}

// Tiles/PackHash.swift (CryptoKit's SHA-256; D349)
enum PackHash {
    static let hex: @Sendable (Data) -> String = { SHA256Hex.hex($0) }
}

// Tiles/NetworkWatch.swift (Network.framework's NWPathMonitor; D348)
@MainActor @Observable final class NetworkWatch {
    static let shared = NetworkWatch()
    private(set) var path = NetworkPath.unknown
    var online: Bool { path.satisfied }
    var mayPreload: Bool { PreloadSetting.current.allows(satisfied: path.satisfied, constrained: path.constrained, expensive: path.expensive) }
}
extension PreloadSetting {
    static var current: PreloadSetting {
        get { UserDefaults.standard.string(forKey: key).flatMap(PreloadSetting.init(rawValue:)) ?? fallback }
        set { UserDefaults.standard.set(newValue.rawValue, forKey: key) }
    }
}

// Tiles/TileSchemeHandler.swift
@MainActor final class TileSchemeHandler {
    init(workspace: WorkspaceModel) {}
    func register(_ webView: WKWebView, tile: String) {}
    func unregister(_ webView: WKWebView) {}
}

// Tiles/WebTileController.swift
struct JSDialog: Identifiable {
    enum Kind { case alert, confirm, prompt(defaultText: String) }
    let id = UUID()
    var kind: Kind
    var message: String
    var answer: (Bool, String?) -> Void
}
struct TileDialog: Identifiable {
    let id: String
    var spec: DialogSpec
}
@MainActor
@Observable
final class WebTileController: NSObject {
    let workspace: WorkspaceModel
    let tile: String
    let canOpenLinks: Bool
    let webView: WKWebView
    var progress: Double = 0
    var isLoading = true
    var loadError: String?
    var pageTitle: String = ""
    var jsDialog: JSDialog?
    var tileDialog: TileDialog?
    var shareItems: [Any]?
    var canGoBack = false
    var pageBackground: UIColor?
    @ObservationIgnored weak var nav: WorkspaceNav?
    @ObservationIgnored var fit: PageFit?
    convenience init(workspace: WorkspaceModel, tile: String, canOpenLinks: Bool, subpath: String = "", query: String? = nil,
                     fragment: String? = nil) {
        self.init(workspace: workspace, tile: tile, canOpenLinks: canOpenLinks, url: nil)
    }
    convenience init(docs href: String, workspace: WorkspaceModel) {
        self.init(workspace: workspace, tile: "", canOpenLinks: true, url: nil, chromePath: href)
    }
    convenience init(page: XbindPage, workspace: WorkspaceModel) {
        self.init(workspace: workspace, tile: "", canOpenLinks: true, url: nil, page: page)
    }
    init(workspace: WorkspaceModel, tile: String, canOpenLinks: Bool, url: URL?, island: Bool = false, chromePath: String? = nil,
         page: XbindPage? = nil, fit: Double? = nil) {
        self.workspace = workspace
        self.tile = tile
        self.canOpenLinks = canOpenLinks
        webView = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
    }
    func load() {}
    func reload() {}
    func goBack() {}
    func reopen() {}
    func close() {}
    func resolveDialog(_ id: String, button: XbinCore.JSONValue?, values: [String: XbinCore.JSONValue]) {}
}

// Tiles/TileScreens.swift
struct TileScreen: View {
    let workspace: WorkspaceModel
    let path: String
    var subpath: String = ""
    var fragment: String?
    var body: some View { EmptyView() }
}
struct WindowScreen: View {
    let workspace: WorkspaceModel
    let window: PushedWindow
    var body: some View { EmptyView() }
}
struct WebViewHost: View {
    let webView: WKWebView
    var body: some View { EmptyView() }
}
struct JSDialogButtons: View {
    let dialog: JSDialog?
    let done: (Bool, String?) -> Void
    var body: some View { EmptyView() }
}
struct ShareSheet: View {
    let items: [Any]
    var body: some View { EmptyView() }
}
struct TileDialogSheet: View {
    let from: String
    let dialog: TileDialog
    let resolve: (XbinCore.JSONValue?, [String: XbinCore.JSONValue]) -> Void
    var body: some View { EmptyView() }
}

// Shell/ScannerAndSSO.swift (VisionKit, AuthenticationServices)
struct QRScanButton: View {
    let found: (String) -> Void
    var body: some View { EmptyView() }
}
struct SSOButton: View {
    let server: ServerOrigin
    let label: String
    let flow: OnboardingFlow
    var body: some View { EmptyView() }
}

// Tiles/AgentTile.swift (D233): the workspace agent's native view in its container.
@MainActor @Observable final class AgentRuntimeBox {
    var live: Bool { false }
    func show(_ view: AgentBridge.PageView) {}
    func close() {}
}
struct AgentTileView: View {
    let workspace: WorkspaceModel
    let tile: TileInfo
    let box: AgentRuntimeBox
    var compact: Bool
    var opened: () -> Void
    var body: some View { EmptyView() }
}

// Shared/AgentNoticeStore.swift (the extension's settings): AppSettings copies the app's lock there (D241).
enum AgentNoticeStore {
    static func setAppLock(_ on: Bool, group: String?) {}
    static func counts(group: String?) -> [String: Int] { [:] }
}

// NSObject's in the SDK (here, not in the UIKit stubs: an extension's can't be overridden, and UIAccessibilityElement's is)
extension NSObject { @MainActor var accessibilityFrame: CGRect { .zero } }
