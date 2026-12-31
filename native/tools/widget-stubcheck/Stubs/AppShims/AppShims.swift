import Foundation
import UIKit
import XbinAgent
import XbinCore

// The app types App/Push touches, declared as the app declares them
// (App/Model, Shared/) with bodies elided. Keep them in step with the real
// declarations: what this checks is our use of ActivityKit, the packages
// and concurrency, not these.

@MainActor final class AppModel {
    static let shared = AppModel()
    private(set) var workspaces: [WorkspaceModel] = []
    func workspace(_ id: String) -> WorkspaceModel? { workspaces.first { $0.id == id } }
    func open(link: DeepLink) {}
    // the notification inbox (D347): App/Model/InboxModel.swift
    func isAt(app: String?, link: String) async -> Bool { false }
}

@MainActor final class WorkspaceModel {
    let id: String
    private(set) var record: WorkspaceRecord
    let auth: WorkspaceAuth
    init() { fatalError() }
    var title: String { record.displayTitle }
    var agents: AgentClient { fatalError() }
    func describe(_ error: any Error) -> String { "" }
    // the workspace agent (D241)
    var agent: WorkspaceAgentModel { fatalError() }
    var needsYouCount: Int { 0 }
    func refreshSessions() async {}
    // the notification inbox (D347)
    var inbox: InboxModel { fatalError() }
}

// App/Model/InboxModel.swift, what App/Push touches (D347).
@MainActor final class InboxModel {
    var enabled: Bool { false }
    var known: Bool { false }
    var stands: Bool? { nil }
    func learn() async -> Bool? { nil }
    var pushFeatures: [String]?
    func putAway(_ rows: [String: Int]) {}
    func tell(_ rows: [String: Int]) async {}
    func seen(link: String) {}
    var mirror: InboxMirror { InboxMirror() }
    var badge: Int { 0 }
    func sweep() async -> Date? { nil }
    func act(_ a: NoticeAct, limit: Double = 30, reread: Double = 10) async -> NoticeActOutcome { .done }
    func markOpened(_ id: String) async {}
    func readWhereShown() async {}
}

// App/Model/WorkspaceAgentModel.swift, what App/Push touches (D241).
@MainActor final class WorkspaceAgentModel {
    var state: DelegateState? { nil }
    var unreachable: Bool { false }
    var requests: [DelegateRequest] { [] }
    var changesets: [AdminChangeSet] { [] }
    var cardCounts: (has: Bool, paused: Bool, pending: Int, agents: Int) { (false, false, 0, 0) }
    func refresh() async {}
    func readForNotice(_ id: String) async -> (request: DelegateRequest?, reachable: Bool) { (nil, false) }
    func readSetForNotice(_ id: String) async -> (set: AdminChangeSet?, reachable: Bool) { (nil, false) }
    func decideForNotice(_ req: APIRequest, id: String?) async -> DelegateOutcome { .failed("") }
    func message(conversation: String, text: String) async -> String? { nil }
    func tileName(_ path: String) -> String { path }
}

// App/Model/PushHealth.swift, what App/Push reports into (D394).
@MainActor final class PushHealth {
    static let shared = PushHealth()
    func permissionRead(_ p: PushPermission) {}
    func tokenArrived() {}
    func tokenFailed(_ words: String) {}
    func relayStep(_ ws: String, error: String?, newHandle: Bool) {}
    func xbindStep(_ ws: String, error: String?) {}
    func confirmed(_ ws: String) {}
    func listed(_ ws: String, _ json: XbinCore.JSONValue) {}
    func forget(_ ws: String) {}
}

@MainActor final class TunnelManager {
    static let shared = TunnelManager()
    func inBackground(_ work: @MainActor () async -> Void) async { await work() }
}

final class AppTransport: NSObject, APITransport, @unchecked Sendable {
    static let shared = AppTransport()
    func send(_ r: APIRequest, to origin: ServerOrigin) async throws -> APIResponse { fatalError() }
}

enum AppInfo {
    static var bundleID: String { "dev.xbin.app" }
    static var version: String { "" }
    static var apnsProduction: Bool { false }
    static var sharedKeychainGroup: String? { nil }
}

enum AppSettings {
    static var effectivePushRelay: String { "" }
    static var appLock: Bool { false }
}

enum Keychain {
    enum Accessibility { case whenUnlockedThisDevice, afterFirstUnlockThisDevice }
    static func read(service: String, account: String, group: String? = nil) -> Data? { nil }
    @discardableResult
    static func write(_ data: Data, service: String, account: String, group: String? = nil,
                      accessibility: Accessibility = .whenUnlockedThisDevice) -> Bool { true }
    static func delete(service: String, account: String, group: String? = nil) {}
    static func lockedOut(service: String, account: String, group: String? = nil) -> Bool { false }
}

struct PushKeyring: Codable, Equatable {
    struct Entry: Codable, Equatable {
        var workspace: String
        var pushWorkspace: String?
        var privateKey: Data
        var secrets: [PushSecret]?
        var title: String?
        var address: String?
    }
    var entries: [Entry] = []
    static let service = "dev.xbin.push"
    static let account = "keyring"
    static func load(group: String?) -> PushKeyring { PushKeyring() }
    @discardableResult
    func save(group: String?) -> Bool { true }
    subscript(workspace: String) -> Entry? { entries.first { $0.workspace == workspace } }
    mutating func upsert(_ e: Entry) {}
    mutating func remove(_ workspace: String) {}
}

enum PushCrypto {
    static func newKeyPair() -> (privateKey: Data, publicKey: Data) { (Data(), Data()) }
    static func publicKey(of privateKey: Data) -> Data? { nil }
    static func open(_ env: PushEnvelope, privateKey raw: Data, secrets: [Data] = []) -> Data? { nil }
    struct Exchange {
        init() throws {}
        var publicKey: Data { Data() }
        func secret(from encapsulated: Data, at now: Double) throws -> PushSecret { PushSecret(id: "", key: Data(), made: now) }
    }
}
