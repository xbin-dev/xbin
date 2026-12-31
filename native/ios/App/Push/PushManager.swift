import Foundation
import UIKit
import UserNotifications
import XbinCore

/// Push, the app side (native/spec/push.md): the APNs token, one relay
/// handle per workspace, the registration with each xbind, and keeping it
/// working on launch and foreground (§1.4). The relay URL is configuration
/// (the project's relay, https://notif-fwd.xbin.dev, by default:
/// AppInfo.defaultPushRelay); with none set, push stays off and nothing is
/// sent anywhere.
@MainActor
final class PushManager {
    static let shared = PushManager()

    /// The kinds this app asks for (registration `kinds`; none = all):
    /// PushAPI.appKinds — `account` since D181 (a registration made without
    /// it is renewed by maintain's kinds check).
    static let kinds = PushAPI.appKinds

    private(set) var apnsToken: String?
    /// ActivityKit's push-to-start token (hex), once it gives one
    /// (LiveActivities); registered per workspace as `startHandle`.
    private(set) var pushToStartToken: String?
    /// …and the workspace agent card's (its own type: AgentLiveActivity),
    /// registered as `agentStartHandle` (D241).
    private(set) var agentPushToStartToken: String?
    private var running = false
    private var rerun = false

    var relay: ServerOrigin? {
        let s = AppSettings.effectivePushRelay
        return s.isEmpty ? nil : try? ServerOrigin(string: s)
    }

    var keyGroup: String? { AppInfo.sharedKeychainGroup }

    // MARK: APNs

    /// Asks for permission (once) and registers with APNs. Called when a
    /// workspace is added and on launch when push is configured. What the
    /// system answers is kept for the diagnostics (D394, PushHealth).
    func start() async {
        LiveActivities.shared.start() // local cards work without push
        AgentLiveActivity.shared.start()
        let center = UNUserNotificationCenter.current()
        // the workspace agent's categories too (D241): its follow-ups are the
        // app's own notifications, with or without push
        NoticeCategories.setApp(Self.categories.union(AgentNotifications.categories))
        guard relay != nil else {
            await readPermission()
            return
        }
        #if DEBUG
        // The UI tests (D394): the permission the seam names, never the system's alert.
        if let seam = Self.permissionSeam {
            PushHealth.shared.permissionRead(seam)
            if seam.allowed { await register() }
            return
        }
        #endif
        let granted = (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) ?? false
        await readPermission()
        if granted { await register() }
    }

    /// Asks Apple for the device token (permission given). Also when the app
    /// comes to the front without one (cameToFront): permission given since
    /// in Settings, or an ask that failed.
    func register() async {
        #if DEBUG
        // The UI tests (D241): a simulator whose Mac can't reach Apple gets no
        // APNs token; `-XbinFakeAPNsToken <hex>` stands in for it — the
        // development relay spools, and simctl push delivers, whatever it says.
        if let fake = UserDefaults.standard.string(forKey: "XbinFakeAPNsToken"), !fake.isEmpty {
            apnsToken = fake
            PushHealth.shared.tokenArrived()
            await maintainAll()
            return
        }
        #endif
        UIApplication.shared.registerForRemoteNotifications()
    }

    func didRegister(deviceToken: Data) {
        apnsToken = APNsToken.hex(deviceToken)
        PushHealth.shared.tokenArrived()
        Task { await maintainAll() }
    }

    static var categories: Set<UNNotificationCategory> {
        let open = NoticeCategories.open, mute = NoticeCategories.mute // (a tile's with buttons of its own ends with the same two, D423)
        // xbind's notices that link its partitions page (D181): the page,
        // and no Mute — a tile's mute doesn't hold them back.
        let partitions = UNNotificationAction(identifier: "open", title: "Open your partitions", options: [.foreground])
        // A sign-in someone else made for the account: decided on the
        // partitions page, after the device is unlocked.
        let review = UNNotificationAction(identifier: "open", title: "Review…", options: [.foreground, .authenticationRequired])
        // (each says when it is swiped away: NoticeCategories.make)
        return [
            NoticeCategories.make("xbin.agent.needs-you", [open]),
            NoticeCategories.make("xbin.agent.turn", [open]),
            NoticeCategories.make("xbin.tile", [open, mute]),
            NoticeCategories.make(PushPayload.Kind.pageCategory(.partitions), [partitions]),
            NoticeCategories.make(PushPayload.Kind.accountCategory, [review]),
            NoticeCategories.make("xbin.test", []),
        ]
    }

    /// The page `link` names is showing what its notifications said (D181:
    /// the partitions page lists its notices, holds and asks itself). Where
    /// the phones have a state of their own (`inbox/2`) that opens their rows
    /// and ends the quiet ones: what isn't quiet stands until it is answered
    /// or put away. Else, and for one without a row, it goes from
    /// Notification Center.
    func clearDelivered(workspace: String, link: String) {
        let stands = AppModel.shared.workspace(workspace)?.inbox.stands == true
        if stands { AppModel.shared.workspace(workspace)?.inbox.seen(link: link) }
        UNUserNotificationCenter.current().getDeliveredNotifications { notes in
            PhoneAlerts.shared.takeBack(notes.filter {
                let info = $0.request.content.userInfo
                return info["app"] as? String == workspace && info["link"] as? String == link && (!stands || info["nid"] == nil)
            }.map(\.request.identifier))
        }
    }

    // MARK: Per workspace

    private func stateKey(_ ws: String) -> String { ws }

    func state(_ ws: String) -> PushState {
        guard let d = Keychain.read(service: "dev.xbin.pushstate", account: ws),
              let s = try? JSONDecoder().decode(PushState.self, from: d) else { return PushState() }
        return s
    }

    func setState(_ s: PushState, _ ws: String) {
        if let d = try? JSONEncoder().encode(s) { Keychain.write(d, service: "dev.xbin.pushstate", account: ws) }
    }

    /// The push device id: the device-login id, or a stable app id for a
    /// workspace signed in without a device (development tokens).
    func deviceID(_ w: WorkspaceModel) -> String { w.record.deviceId ?? "app-" + String(w.id.prefix(18)) }

    /// The workspace's X25519 key, made on first use and shared with the
    /// extension (Keychain group, after-first-unlock). It stays: an xbind
    /// from before secrets, or one put back, seals with it alone.
    private func publicKey(for w: WorkspaceModel) -> String {
        var ring = PushKeyring.load(group: keyGroup)
        // where the extension may fetch its notifications' pictures (D438)
        let address = NoticePicture.address(of: w.record)
        if let e = ring[w.id], let pub = PushCrypto.publicKey(of: e.privateKey) {
            if e.title != w.title || e.address != address {
                var e2 = e
                e2.title = w.title
                e2.address = address
                ring.upsert(e2)
                ring.save(group: keyGroup)
            }
            return Base64URL.encode(pub)
        }
        let pair = PushCrypto.newKeyPair()
        ring.upsert(.init(workspace: w.id, pushWorkspace: nil, privateKey: pair.privateKey, title: w.title, address: address))
        ring.save(group: keyGroup)
        return Base64URL.encode(pair.publicKey)
    }

    /// The registrations on workspace `ws`, asked as this phone always asks:
    /// with the secrets it holds, for the workspace seals with no other
    /// (push.md §1.4).
    func look(_ ws: String) -> APIRequest { PushAPI.look(secrets: (PushKeyring.load(group: keyGroup)[ws]?.secrets ?? []).map(\.id)) }

    private func rememberPushWorkspace(_ w: WorkspaceModel, _ pushWS: String) {
        var ring = PushKeyring.load(group: keyGroup)
        guard var e = ring[w.id], e.pushWorkspace != pushWS else { return }
        e.pushWorkspace = pushWS
        ring.upsert(e)
        ring.save(group: keyGroup)
    }

    func workspaceAdded(_ w: WorkspaceModel) {
        Task {
            await start()
            await maintain(w)
        }
    }

    func maintainAll() async {
        guard !running else {
            rerun = true // a token arrived meanwhile: once more after this round
            return
        }
        running = true
        defer { running = false }
        repeat {
            rerun = false
            for w in AppModel.shared.workspaces { await maintain(w) }
        } while rerun
    }

    /// ActivityKit gave a (new) push-to-start token.
    func pushToStartTokenChanged(_ hex: String) async {
        guard hex != pushToStartToken else { return }
        pushToStartToken = hex
        await maintainAll()
    }

    /// …the workspace agent card's (D241).
    func agentPushToStartTokenChanged(_ hex: String) async {
        guard hex != agentPushToStartToken else { return }
        agentPushToStartToken = hex
        await maintainAll()
    }

    /// The kinds `w`'s registration asks for: every agent kind unless the
    /// person turned one off for that workspace (D241, AgentNotifyPrefs) —
    /// and, where the workspace has the notification inbox (D347), `inbox`:
    /// the background push that names rows whose alert is to go
    /// (`inbox.clear`). Never on an older xbind: its registration stays
    /// what it was.
    func kinds(_ w: WorkspaceModel) -> [String] {
        AgentNotifications.shared.prefs(w).kinds(base: Self.kinds) + (w.inbox.enabled ? [InboxRoute.pushKind] : [])
    }

    /// Push is set up for the workspace (a relay, a token, a handle):
    /// Live Activities there get push tokens.
    func canPush(_ w: WorkspaceModel) -> Bool {
        relay != nil && apnsToken != nil && state(w.id).handle != nil
    }

    /// push.md §1.4 for one workspace. Each step's failure is kept with its
    /// words and time (D394, PushHealth) — the relay's, then the
    /// workspace's — and tried again next foreground. `force` (Register
    /// again): a fresh relay handle and a fresh registration, whatever the
    /// plan says.
    func maintain(_ w: WorkspaceModel, force: Bool = false) async {
        guard let relay, let token = apnsToken else { return }
        let health = PushHealth.shared
        let key = publicKey(for: w)
        let dev = deviceID(w)
        var st = state(w.id)
        let listed = try? await w.auth.json(look(w.id))
        if let listed { w.inbox.pushFeatures = PushAPI.features(listed) }
        if let listed { health.listed(w.id, listed) }
        let server: PushStatus? = listed.map(PushStatus.init(json:))
        let wanted = kinds(w)
        var plan = PushMaintenance.plan(state: st, apnsToken: token, relay: relay.origin, publicKey: key, kinds: wanted,
                                        deviceId: dev, server: server)
        if force { plan = st.handle.map { .replaceHandle(old: $0) } ?? .newHandle }
        do {
            switch plan {
            case .none:
                health.confirmed(w.id)
                if let s = server, !s.workspace.isEmpty { rememberPushWorkspace(w, s.workspace) }
                await maintainStart(w, publicKey: key, deviceId: dev, serverHasIt: listed.flatMap { PushAPI.hasPushToStart($0, deviceId: dev) })
                await maintainAgentStart(w, publicKey: key, deviceId: dev, listed: listed)
                await maintainSecret(w, publicKey: key, deviceId: dev, listed: listed)
                return
            case .newHandle:
                st.handle = try await newHandle(relay, token)
                st.relay = relay.origin
                health.relayStep(w.id, error: nil, newHandle: true)
            case .replaceHandle(let old):
                _ = try? await AppTransport.shared.send(PushRelayAPI.deleteHandle(old), to: relay)
                st.handle = try await newHandle(relay, token)
                st.relay = relay.origin
                health.relayStep(w.id, error: nil, newHandle: true)
            case .updateToken(let h):
                let r = try await AppTransport.shared.send(
                    PushRelayAPI.updateHandle(h, apnsToken: token, topic: AppInfo.bundleID, production: AppInfo.apnsProduction), to: relay)
                if r.status == 404 { st.handle = try await newHandle(relay, token) } // the relay forgot it
                else if !r.isSuccess { throw APIError(r) }
                health.relayStep(w.id, error: nil, newHandle: r.status == 404)
            case .register:
                break
            }
        } catch {
            health.relayStep(w.id, error: w.describe(error), newHandle: false)
            return
        }
        st.apnsToken = token
        guard let handle = st.handle else { return }
        do {
            let reg = try await w.auth.json(PushAPI.register(deviceId: dev, handle: handle, publicKey: key, kinds: wanted))
            health.xbindStep(w.id, error: nil)
            health.listed(w.id, reg)
            let status = PushStatus(json: reg)
            st.publicKey = key
            st.kinds = wanted
            st.pushWorkspace = status.workspace
            setState(st, w.id)
            if !status.workspace.isEmpty { rememberPushWorkspace(w, status.workspace) }
            await maintainStart(w, publicKey: key, deviceId: dev, serverHasIt: PushAPI.hasPushToStart(reg, deviceId: dev))
            let after = try? await w.auth.json(look(w.id))
            await maintainAgentStart(w, publicKey: key, deviceId: dev, listed: after)
            await maintainSecret(w, publicKey: key, deviceId: dev, listed: after)
        } catch {
            health.xbindStep(w.id, error: w.describe(error))
        }
    }

    /// Push-to-start for one workspace (LiveStartPlan): a relay handle for
    /// ActivityKit's push-to-start token under the device handle, given to
    /// xbind as the registration's `startHandle` — or taken back when the
    /// user turned it off.
    private func maintainStart(_ w: WorkspaceModel, publicKey key: String, deviceId dev: String, serverHasIt: Bool?) async {
        guard let relay, let handle = state(w.id).handle else { return }
        var ls = liveStart(w.id)
        let plan = LiveStartPlan.plan(enabled: LiveActivities.enabled && LiveActivities.pushToStart, token: pushToStartToken,
                                      state: ls, deviceHandle: handle, serverHasIt: serverHasIt)
        let start: String
        switch plan {
        case .none:
            return
        case .create(let token):
            let req = PushRelayAPI.newActivityHandle(apnsToken: token, parent: handle, topic: AppInfo.bundleID,
                                                     production: AppInfo.apnsProduction, start: true)
            guard let r = try? await AppTransport.shared.send(req, to: relay), r.isSuccess,
                  let json = try? r.json(), let h = PushRelayAPI.handle(from: json) else { return }
            ls = LiveStartState(token: token, handle: h, parent: handle)
            start = h
        case .clear:
            ls = LiveStartState()
            start = ""
        }
        let reg = PushAPI.register(deviceId: dev, handle: handle, publicKey: key, kinds: kinds(w), startHandle: start)
        guard (try? await w.auth.json(reg)) != nil else { return }
        setLiveStart(ls, w.id)
    }

    /// The workspace agent card's push-to-start (D241): a relay handle for
    /// its token, registered as `agentStartHandle` — only with an xbind
    /// that has the card (`features`), Live Activities on and the card on
    /// for that workspace.
    private func maintainAgentStart(_ w: WorkspaceModel, publicKey key: String, deviceId dev: String, listed: JSONValue?) async {
        guard let relay, let handle = state(w.id).handle else { return }
        let feature = PushAPI.features(listed).contains("agent-activity/1")
        guard feature || listed == nil else { return } // an older xbind: nothing to register (listed nil: unknown, try)
        var ls = liveStart(w.id, service: "dev.xbin.liveagentstart")
        let on = LiveActivities.enabled && LiveActivities.pushToStart && AgentNotifications.shared.prefs(w).liveActivity
        let plan = LiveStartPlan.plan(enabled: on, token: agentPushToStartToken, state: ls, deviceHandle: handle,
                                      serverHasIt: listed.flatMap { PushAPI.hasAgentPushToStart($0, deviceId: dev) })
        let start: String
        switch plan {
        case .none:
            return
        case .create(let token):
            let req = PushRelayAPI.newActivityHandle(apnsToken: token, parent: handle, topic: AppInfo.bundleID,
                                                     production: AppInfo.apnsProduction, start: true)
            guard let r = try? await AppTransport.shared.send(req, to: relay), r.isSuccess,
                  let json = try? r.json(), let h = PushRelayAPI.handle(from: json) else { return }
            ls = LiveStartState(token: token, handle: h, parent: handle)
            start = h
        case .clear:
            ls = LiveStartState()
            start = ""
        }
        let reg = PushAPI.register(deviceId: dev, handle: handle, publicKey: key, kinds: kinds(w), startHandle: nil, agentStartHandle: start)
        guard (try? await w.auth.json(reg)) != nil else { return }
        setLiveStart(ls, w.id, service: "dev.xbin.liveagentstart")
    }

    /// The secret `w` seals with beside the X25519 key (push.md §1.1):
    /// another one when it uses none that this phone holds, and once a week.
    /// The phone keeps it first; the workspace uses it from the look after,
    /// and what came before opens with the former ones.
    private func maintainSecret(_ w: WorkspaceModel, publicKey key: String, deviceId dev: String, listed: JSONValue?) async {
        guard let listed, PushAPI.features(listed).contains(PushAPI.secretFeature), let handle = state(w.id).handle else { return }
        let used = PushStatus(json: listed).devices.first { $0.deviceId == dev }?.secretId
        let now = Date().timeIntervalSince1970
        guard PushSecret.wanted(PushKeyring.load(group: keyGroup)[w.id]?.secrets ?? [], used: used, now: now),
              let exchange = try? PushCrypto.Exchange(),
              let answer = try? await w.auth.json(PushAPI.register(deviceId: dev, handle: handle, publicKey: key, kinds: kinds(w),
                                                                   exchange: exchange.publicKey)),
              let theirs = PushAPI.exchange(answer), let secret = try? exchange.secret(from: theirs, at: now) else { return }
        var ring = PushKeyring.load(group: keyGroup)
        guard var e = ring[w.id] else { return }
        e.secrets = PushSecret.adding(secret, to: e.secrets ?? [])
        ring.upsert(e)
        guard ring.save(group: keyGroup), let said = try? await w.auth.json(look(w.id)) else { return }
        PushHealth.shared.listed(w.id, said)
    }

    private func liveStart(_ ws: String, service: String) -> LiveStartState {
        guard let d = Keychain.read(service: service, account: ws),
              let s = try? JSONDecoder().decode(LiveStartState.self, from: d) else { return LiveStartState() }
        return s
    }

    private func setLiveStart(_ s: LiveStartState, _ ws: String, service: String) {
        if let d = try? JSONEncoder().encode(s) { Keychain.write(d, service: service, account: ws) }
    }

    private func liveStart(_ ws: String) -> LiveStartState {
        guard let d = Keychain.read(service: "dev.xbin.livestart", account: ws),
              let s = try? JSONDecoder().decode(LiveStartState.self, from: d) else { return LiveStartState() }
        return s
    }

    private func setLiveStart(_ s: LiveStartState, _ ws: String) {
        if let d = try? JSONEncoder().encode(s) { Keychain.write(d, service: "dev.xbin.livestart", account: ws) }
    }

    private func newHandle(_ relay: ServerOrigin, _ token: String) async throws -> String {
        let r = try await AppTransport.shared.send(
            PushRelayAPI.newHandle(apnsToken: token, topic: AppInfo.bundleID, production: AppInfo.apnsProduction), to: relay)
        guard r.isSuccess, let h = PushRelayAPI.handle(from: try r.json()) else { throw APIError(r) }
        return h
    }

    /// Removing a workspace cuts it off at the relay and on xbind.
    func workspaceRemoved(_ w: WorkspaceModel) async {
        let st = state(w.id)
        if let relay, let h = st.handle { _ = try? await AppTransport.shared.send(PushRelayAPI.deleteHandle(h), to: relay) }
        _ = try? await w.auth.send(PushAPI.unregister(deviceId: deviceID(w)))
        Keychain.delete(service: "dev.xbin.pushstate", account: w.id)
        Keychain.delete(service: "dev.xbin.livestart", account: w.id)
        Keychain.delete(service: "dev.xbin.liveagentstart", account: w.id)
        PushHealth.shared.forget(w.id)
        LiveActivities.shared.workspaceRemoved(w.id)
        AgentLiveActivity.shared.end(workspace: w.id)
        AgentNoticeStore.forget(w.id, group: keyGroup)
        let id = w.id
        PhoneAlerts.shared.with { $0.forget(id, alerts: true, now: Date().timeIntervalSince1970) }
        NoticePictures.forget(app: id)
        var ring = PushKeyring.load(group: keyGroup)
        ring.remove(w.id)
        ring.save(group: keyGroup)
    }

    /// "Mute this tile" (a notification action): adds the tile to the
    /// user's muted list on that workspace.
    func mute(tile: String, in w: WorkspaceModel) async {
        let cur = (try? await w.auth.json(APIRequest("GET", PushAPI.prefs))).map(PushAPI.mutedTiles) ?? []
        guard !cur.contains(tile) else { return }
        _ = try? await w.auth.send(PushAPI.setMuted(cur + [tile]))
    }

    /// The test notification (D391): each phone's answer in xbind's words
    /// (an older xbind's count: the app's words, as before); a refusal's,
    /// the status sentence `held` for its code.
    func sendTest(_ w: WorkspaceModel, held: @escaping (String) -> String? = { _ in nil }) async -> PushTestAnswer {
        do {
            let r = try await w.auth.send(APIRequest("POST", PushAPI.test))
            return PushTestAnswer.from(status: r.status, json: try? r.json(), error: APIError(r).description, held: held)
        } catch { return PushTestAnswer(words: w.describe(error), sent: false) }
    }
}
