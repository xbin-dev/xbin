import Foundation
import XbinCore

// A workspace's refresh in named steps (D395; XbinCore RefreshMachine has
// the rules — one at a time, each step within its deadline, failures
// recorded and tried again — and RefreshWords the words). Here: what each
// step does, and the seams the UI tests hold steps with (Debug only).
//
//   connect → sign in → whoami → catalog ‖ screens ‖ phone arrangement ‖ reports ‖ theme
//     → layout (Home is rebuilt: the tiles are in) → branding ‖ sessions ‖ partitions ‖ agent → tunnel upgrade
//
// Foundation and the app's own types only: app-stubcheck compiles this file.

@MainActor
extension WorkspaceModel {
    /// Signs in if needed, then reads who the person is, the tiles, the
    /// screens, the layout, and the rest. One at a time: a call while one
    /// runs joins it or the one queued after it (RefreshMachine.run). What
    /// loaded stays; failures land in ``refreshStatus`` (and
    /// ``lastError`` / ``signInProblem``).
    func refresh(_ why: RefreshWhy = .asked) async {
        refreshedOnce = true
        if why == .asked { AppModel.signInGate.release(id) } // (the person's: it may ask for Face ID again, D408)
        await refresher.run(why)
    }

    func makeRefresher() -> RefreshMachine {
        let m = RefreshMachine { [weak self] in self?.refreshPlan() ?? [] }
        m.onChange = { [weak self] s in self?.refreshStatus = s }
        let ws = id
        m.log = { tunnelLog($0, workspace: ws) }
        m.mayRetry = { [weak self] in self?.events.policy.wanted ?? false }
        m.ended = { [weak self] s in self?.refreshEnded(s) }
        #if DEBUG
        m.before = { [weak m] step in
            // the sign-in held is one that signs: the mark says so (D402)
            let signs = step == .signIn && RefreshDebug.shared.holds(step)
            if signs { m?.signIn(true) }
            await RefreshDebug.shared.hold(step)
            if signs { m?.signIn(false) }
        }
        #endif
        return m
    }

    /// What depends on the outcome: the error line, the sign-in bar, when
    /// the person last saw the workspace answer.
    private func refreshEnded(_ s: RefreshStatus) {
        guard let e = s.lastError else {
            lastError = nil
            signInProblem = nil
            lastActivity = Date()
            return
        }
        lastError = RefreshWords.sentence(e)
        // it asked before it was the one open, and is by now (a window appears before the app is active)
        if waitsToBeOpen {
            waitsToBeOpen = false
            if AppModel.shared.openWorkspace == id { Task { await refresh(.front) } }
        }
    }

    /// The steps, in their stages (RefreshMachine.Stage: side by side).
    func refreshPlan() -> [RefreshMachine.Stage] {
        func step(_ s: RefreshStep, _ work: @escaping @MainActor @Sendable (WorkspaceModel) async throws -> RefreshMachine.StepResult)
            -> RefreshMachine.Step {
            RefreshMachine.Step(s) { [weak self] in
                guard let self else { return .skipped("the workspace was closed") }
                #if DEBUG
                try RefreshDebug.shared.failIfAsked(s)
                #endif
                do {
                    return try await work(self)
                } catch let e as SignInError where s.required {
                    // the person must act: the sign-in bar says how (.notOpen: it signs in once it is the one open)
                    if e == .notOpen { self.waitsToBeOpen = true } else { self.signInProblem = e }
                    throw e
                }
            }
        }
        return [
            .init([step(.connect) { w in _ = try await w.transport.ready(); return .ok }]),
            .init([step(.signIn) { w in
                if try await w.auth.signInIfNeeded() { return .ok }
                return await w.auth.credential == nil ? .skipped("no session, and none this device can renew") : .skipped("signed in already")
            }]),
            .init([step(.whoami) { w in try await w.readWhoami(); return .ok }]),
            .init([step(.catalog) { w in try await w.readCatalog(); return .ok },
                   step(.screens) { w in
                       let j = try await w.auth.json(APIRequest("GET", "/api/xbin/screens"))
                       w.shared = SharedScreens(json: j)
                       w.raw.screens = j
                       return .ok
                   },
                   step(.mobileScreens) { w in
                       let r = try await w.auth.send(APIRequest("GET", MobileScreens.path))
                       guard r.status == 200 || r.status == 404 else { throw APIError(r) }
                       let legacy = r.status == 200 ? try? r.json() : nil
                       w.mobile = MobileScreens(json: legacy)
                       w.raw.legacy = legacy
                       return r.status == 404 ? .skipped("no arrangement from an older app") : .ok
                   },
                   step(.reports) { w in
                       let j = try await w.auth.json(APIRequest("GET", TileStatuses.path))
                       w.statuses = TileStatuses(json: j)
                       w.raw.report = j
                       return .ok
                   },
                   step(.theme) { w in
                       let r = try await w.auth.send(APIRequest("GET", AppearancePref.path))
                       guard r.status == 200 || r.status == 404 else { throw APIError(r) }
                       w.appearance = AppearancePref(json: r.status == 200 ? try? r.json() : nil)
                       return .ok
                   }]),
            .init([step(.layout) { w in
                // Home is rebuilt from what is there, even when the layout couldn't be read: the tiles are in
                var failure: (any Error)?
                do {
                    let j = try await w.readLayout()
                    w.layout = PersonalLayout(json: j)
                    w.raw.layout = j
                } catch {
                    failure = error
                }
                w.rebuildHome()
                w.saveSnapshot()
                if let failure { throw failure }
                return .ok
            }]),
            .init([step(.branding) { w in try await w.readBranding(); return .ok },
                   step(.sessions) { w in try await w.readSessions(); return .ok },
                   step(.partitions) { w in
                       guard w.pages[.partitions] != .served, PartitionsEntry.worthProbing(catalog: w.catalog, whoami: w.whoami) else {
                           return .skipped("nothing partitioned in sight")
                       }
                       _ = await w.availability(of: .partitions)
                       return .ok
                   },
                   step(.agent) { w in await w.agent.refresh(); return .ok }]),
            .init([step(.tunnelUpgrade) { w in await w.upgradeToTunnelIfDue(); return .ok }]),
        ]
    }

    /// whoami: who the person is (and the record's name for them).
    private func readWhoami() async throws {
        let whoJSON = try await auth.json(APIRequest("GET", "/api/xbin/whoami"))
        let who = Whoami(json: whoJSON)
        whoami = who
        raw.whoami = whoJSON
        signInProblem = nil
        lastError = nil // the workspace answered: the old failure's line goes (the mark keeps the record)
        if !who.userID.isEmpty, who.userID != record.user.id || (who.name != record.user.name && !who.name.isEmpty) {
            var r = await auth.record
            r.user = WorkspaceUser(id: who.userID, name: who.name.isEmpty ? r.user.name : who.name)
            update(record: r)
        }
    }

    private func readCatalog() async throws {
        let j = try await auth.json(APIRequest("GET", "/api/xbin/components"))
        let fresh = Catalog(json: j)
        forgetTilesGone(from: catalog, to: fresh)
        catalog = fresh
        raw.components = j
        catalogLoaded = true
    }

    /// The shell's `layout` pref, as stored (``loadLayout()``'s rules), or
    /// why it couldn't be read — nil only when there is none.
    private func readLayout() async throws -> JSONValue? {
        let r = try await auth.send(LayoutPref.get(LayoutPref.path, writer: AppSettings.installID)) // (the writer, as on its writes: D363)
        if r.status == 200 { return try r.json() }
        guard r.status == 404 else { throw APIError(r) }
        // builds before D125 kept it in shell's bucket (a frame token for shell)
        guard let t = try? await frameTokens.token(for: LayoutPref.legacyComponent) else { return nil }
        let old = try await transport.send(APIRequest("GET", LayoutPref.path,
                                                      headers: [TileScheme.frameTokenHeader: t,
                                                                TileScheme.clientHeader: AppInfo.clientHeader]), to: origin)
        return old.status == 200 ? try? old.json() : nil
    }

    // MARK: Sign-ins and live updates (D395)

    /// Device sign-ins as they happen: the mark says "Signing in" from the
    /// workspace's answer on (D402), the log keeps each point (no token, no key).
    func watchSignIns() {
        let (stream, cont) = AsyncStream<SignInEvent>.makeStream(bufferingPolicy: .unbounded)
        let auth = self.auth
        Task { await auth.observeSignIns { cont.yield($0) } }
        let ws = id
        signInWatch = Task { [weak self] in
            for await e in stream {
                tunnelLog(e.logLine, workspace: ws)
                guard let self else { return }
                switch e {
                case .reaching: break
                case .signing, .signed: self.refresher.signIn(true)
                case .succeeded, .failed: self.refresher.signIn(false)
                }
            }
        }
    }

    /// The events socket's state changed: Connection follows, the log says
    /// so, and a refresh that failed runs again once it opens.
    func liveChanged(_ s: EventStreamState) {
        if s.kind != live.kind { tunnelLog(s.logLine, workspace: id) }
        let opened = s.kind != live.kind
        live = s
        guard case .connected = s else { return }
        if opened { building = [:]; buildHeard = [:] } // builds ended while nobody listened: what is read now says them
        refresher.transportCameBack(.streamOpened)
    }

    /// What the mark says now (nil: nothing), from the refresh, the
    /// transport's report and the phone's network.
    func mark(now: Date) -> WorkspaceMark? {
        WorkspaceMark.make(online: NetworkWatch.shared.online, status: refreshStatus,
                           transport: TunnelManager.shared.activity(of: id), now: now)
    }

    /// Settings' Connection row: the mark's words while there are some,
    /// else how requests travel.
    var connectionSummary: String {
        if let m = mark(now: Date()), m.kind != .working { return m.title }
        return tunnelStatus.summary(server: origin)
    }
}

#if DEBUG
/// Debug builds' seams for the UI tests (D395), in the spirit of
/// `-XbinUnreachable`: `-XbinHoldStep <step>` holds the refresh at that
/// step (a ``RefreshStep`` raw value: `connect` says Connecting, `signIn`
/// Signing in, `whoami` Loading tiles, `agent` Loading the rest) — once per
/// launch, before its deadline starts — until Connection's "Let the held
/// step go" (`debug-release-step`) or `-XbinHoldSeconds <n>`;
/// `-XbinFailStep <step>` fails that step every time as a server that
/// doesn't answer does ("Could not connect to the server."), until the same
/// control; `-XbinHoldTunnel <phase>` (a ``TransportPhase``: `forwarder`,
/// `reaching`, `checking`) holds a tunnel's bring-up there once, so its
/// words show (`-XbinTunnelForward` reaches `forwarder`). A test forces the
/// state; it never races it.
@MainActor
final class RefreshDebug {
    static let shared = RefreshDebug()

    let holdStep = UserDefaults.standard.string(forKey: "XbinHoldStep").flatMap(RefreshStep.init(rawValue:))
    let failStep = UserDefaults.standard.string(forKey: "XbinFailStep").flatMap(RefreshStep.init(rawValue:))
    let holdTunnelPhase = UserDefaults.standard.string(forKey: "XbinHoldTunnel").flatMap(TransportPhase.init(rawValue:))
    let holdSeconds = UserDefaults.standard.double(forKey: "XbinHoldSeconds")
    private(set) var released = false
    private var held = false
    private var tunnelHeld = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    /// A knob is set and not yet let go of (Connection shows the control).
    var active: Bool { !released && (holdStep != nil || failStep != nil || holdTunnelPhase != nil) }

    func holds(_ step: RefreshStep) -> Bool { !released && !held && step == holdStep }

    func hold(_ step: RefreshStep) async {
        guard holds(step) else { return }
        held = true
        tunnelLog("debug: holding the refresh at \(step.rawValue)")
        await wait()
    }

    func holdTunnel(_ p: TransportPhase) async {
        guard !released, !tunnelHeld, p == holdTunnelPhase else { return }
        tunnelHeld = true
        tunnelLog("debug: holding the tunnel's bring-up at \(p.rawValue)")
        await wait()
    }

    private func wait() async {
        if holdSeconds > 0 {
            let s = holdSeconds
            Task { [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(s * 1e9))
                self?.release()
            }
        }
        await withCheckedContinuation { waiting.append($0) }
    }

    func failIfAsked(_ step: RefreshStep) throws {
        guard !released, step == failStep else { return }
        throw NetworkFailure.error(.cannotConnectToHost)
    }

    func release() {
        guard !released else { return }
        released = true
        tunnelLog("debug: the held step goes on")
        let w = waiting
        waiting = []
        for k in w { k.resume() }
    }
}
#endif
