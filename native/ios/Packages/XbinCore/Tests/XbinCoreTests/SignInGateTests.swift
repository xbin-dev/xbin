import Foundation
import Testing
@testable import XbinCore

/// Who may ask for the owner's finger, and when (D408): the loop of
/// 2026-12-23 — two workspaces, every prompt cancelling the other's and
/// bringing the app "to the front" again — and what replaced it.
@Suite struct SignInGateTests {
    static func record(_ id: String) -> WorkspaceRecord {
        var r = WorkspaceRecord(id: id, server: testOrigin, user: WorkspaceUser(id: "u"))
        r.deviceId = "dev-1"
        r.deviceOrigin = "https://xbin.example.com"
        return r
    }

    /// The system's prompt as LocalAuthentication behaves: a second one
    /// cancels the first, and `dismissed` runs whenever one goes away (the
    /// app is active again). A person answers once told to.
    actor Prompts: DeviceKeyStore {
        private(set) var shown: [String] = []
        private(set) var most = 0
        private var up: [(ws: String, k: CheckedContinuation<Void, any Error>)] = []
        private var watchers: [(n: Int, k: CheckedContinuation<Void, Never>)] = []
        var dismissed: (@Sendable () -> Void)?
        func onDismiss(_ f: @escaping @Sendable () -> Void) { dismissed = f }

        func createKey(workspace: String) async throws -> Data { Data() }
        func hasKey(workspace: String) async -> Bool { true }
        func deleteKey(workspace: String) async {}

        func sign(_ message: Data, workspace: String, reason: String) async throws -> DeviceSignature {
            shown.append(workspace)
            for p in up { p.k.resume(throwing: SignInError.cancelled) }
            up = []
            try await withCheckedThrowingContinuation { k in
                up.append((workspace, k))
                most = max(most, up.count)
                for w in watchers where shown.count >= w.n { w.k.resume() }
                watchers.removeAll { shown.count >= $0.n }
            }
            return DeviceSignature(p256: Data("sig:".utf8) + message)
        }
        func answer(_ yes: Bool) {
            for p in up { if yes { p.k.resume() } else { p.k.resume(throwing: SignInError.cancelled) } }
            up = []
            dismissed?()
        }
        /// Waits until `n` prompts were shown in all.
        func shows(_ n: Int) async {
            if shown.count >= n { return }
            await withCheckedContinuation { watchers.append((n, $0)) }
        }
    }

    struct App {
        let server = FakeServer(), keys: Prompts, gate = SignInGate(), auths: [String: WorkspaceAuth]
        init(_ ids: [String] = ["a", "b"], gated: Bool = true) async {
            let k = Prompts(), g = gate, s = server
            keys = k
            await deviceLoginRoutes(s)
            await s.on("GET /x") { r in r.header("Authorization") == nil ? json(401, [:]) : json(200, []) }
            auths = Dictionary(uniqueKeysWithValues: ids.map {
                ($0, WorkspaceAuth(record: SignInGateTests.record($0), transport: s, keys: k, sessions: MemorySessionStore(), clientHeader: "app/1", gate: gated ? g : nil))
            })
        }
        /// What the app does as it comes to the front: each workspace asks for several things.
        func front() -> Task<[String: [String]], Never> {
            Task {
                await withTaskGroup(of: (String, String).self) { g in
                    for (id, a) in auths { for _ in 0..<4 { g.addTask {
                        do { return (id, String(try await a.send(APIRequest("GET", "/x")).status)) } catch { return (id, "\((error as? SignInError).map(String.init(describing:)) ?? "?")") }
                    } } }
                    return await g.reduce(into: [:]) { $0[$1.0, default: []].append($1.1) }
                }
            }
        }
    }

    @Test func onlyTheOpenWorkspaceAsksOnce() async throws {
        let app = await App()
        app.gate.setOpen("a")
        let t = app.front()
        await app.keys.shows(1)
        await app.keys.answer(true)
        let got = await t.value
        #expect(got["a"] == Array(repeating: "200", count: 4))
        #expect(got["b"] == Array(repeating: SignInError.notOpen.description, count: 4))
        #expect(await app.keys.shown == ["a"])
        // nothing of the other's was sent: no challenge asked, none counted against its throttle
        #expect(await app.server.count("POST /login/device/challenge") == 1)
        // opened, it asks in its turn; the first has its session
        app.gate.setOpen("b")
        let u = app.front()
        await app.keys.shows(2)
        await app.keys.answer(true)
        #expect(await u.value == ["a": Array(repeating: "200", count: 4), "b": Array(repeating: "200", count: 4)])
        #expect(await app.keys.shown == ["a", "b"])
    }

    /// The report: every prompt that goes away is "the app is active" to iOS, which starts every workspace again.
    @Test func aPromptThatGoesAwayStartsNoOther() async throws {
        let app = await App()
        app.gate.setOpen("a")
        let again = Box<[Task<[String: [String]], Never>]>([])
        await app.keys.onDismiss { again.mutate { $0.append(app.front()) } }
        let t = app.front()
        await app.keys.shows(1)
        await app.keys.answer(false)
        #expect(await t.value["a"] == Array(repeating: SignInError.cancelled.description, count: 4))
        for a in again.value { #expect(await a.value["a"] == Array(repeating: SignInError.cancelled.description, count: 4)) }
        #expect(again.value.count == 1)
        #expect(await app.keys.shown == ["a"], "turned down once, it is not asked for again")
        // …until the person asks
        let s = Task { try await app.auths["a"]!.signIn() }
        await app.keys.shows(2)
        await app.keys.answer(true)
        #expect(try await s.value.token == "tok-1")
        #expect(await app.keys.shown == ["a", "a"])
    }

    /// One coming to the front, everything turned down: each request in turn asked for a finger of its own, of both
    /// workspaces; with the gate the open one asks once.
    @Test(arguments: [(gated: false, prompts: 8), (gated: true, prompts: 1)])
    func howOftenOneFrontAsks(_ c: (gated: Bool, prompts: Int)) async throws {
        let app = await App(gated: c.gated)
        app.gate.setOpen("a")
        let ended = Box(false)
        let t = Task {
            await withTaskGroup(of: Void.self) { g in
                for a in app.auths.values { g.addTask { for _ in 0..<4 { _ = try? await a.send(APIRequest("GET", "/x")) } } }
            }
            ended.value = true
        }
        while !ended.value { await app.keys.answer(false); await Task.yield() }
        await t.value
        let shown = await app.keys.shown
        #expect(shown.count == c.prompts)
        #expect(Set(shown) == (c.gated ? ["a"] : ["a", "b"]))
    }

    @Test func theyComeOneAtATime() async throws {
        let app = await App()
        // two the person asked for, at once
        let a = Task { try await app.auths["a"]!.signIn() }
        await app.keys.shows(1)
        let b = Task { try await app.auths["b"]!.signIn() }
        while app.gate.waiting == 0 { await Task.yield() }
        #expect(await app.keys.shown == ["a"])
        #expect(await app.server.count("POST /login/device/challenge") == 1, "the one waiting has no challenge running out")
        await app.keys.answer(true)
        await app.keys.shows(2)
        await app.keys.answer(true)
        _ = try await (a.value, b.value)
        #expect(await app.keys.most == 1)
    }

    /// Another workspace opened while this one's sign-in waited its turn.
    @Test func aTurnThatComesTooLateIsNotTaken() async throws {
        let app = await App()
        app.gate.setOpen("a")
        let first = Task { try await app.gate.turn { try await app.keys.sign(Data(), workspace: "lock", reason: "") } } // the app's lock, say
        await app.keys.shows(1)
        let a = Task { try await app.auths["a"]!.send(APIRequest("GET", "/x")) }
        while app.gate.waiting == 0 { await Task.yield() }
        app.gate.setOpen("b")
        await app.keys.answer(true)
        _ = try await first.value
        await #expect(throws: SignInError.notOpen) { try await a.value }
        #expect(await app.keys.shown == ["lock"])
        // not held for it: opened, it asks
        app.gate.setOpen("a")
        try app.gate.check("a")
    }

    @Test func aCancelledWaiterGivesItsTurnAway() async throws {
        let gate = SignInGate(), hold = AsyncStream<Void>.makeStream()
        let began = AsyncStream<Void>.makeStream()
        let one = Task { try await gate.turn { began.continuation.yield(); for await _ in hold.stream { break } } }
        for await _ in began.stream { break }
        let two = Task { try await gate.turn { 2 } }
        while gate.waiting == 0 { await Task.yield() }
        two.cancel()
        await #expect(throws: CancellationError.self) { try await two.value }
        #expect(gate.waiting == 0)
        let three = Task { try await gate.turn { 3 } }
        while gate.waiting == 0 { await Task.yield() }
        hold.continuation.yield()
        try await one.value
        #expect(try await three.value == 3)
    }

    /// The finger was given and the workspace never answered: said once, and not asked for again by itself.
    @Test func aSignatureLostOnTheWayIsHeld() async throws {
        let app = await App()
        app.gate.setOpen("a")
        await app.server.on("POST /login/device") { _ in json(502, ["error": "bad gateway"]) }
        let t = Task { try await app.auths["a"]!.send(APIRequest("GET", "/x")) }
        await app.keys.shows(1)
        await app.keys.answer(true)
        await #expect(throws: SignInError.self) { try await t.value }
        await #expect(throws: SignInError.self) { try await app.auths["a"]!.send(APIRequest("GET", "/x")) }
        #expect(await app.keys.shown == ["a"])
        // back from the background: once more
        app.gate.release(nil)
        await deviceLoginRoutes(app.server)
        let u = Task { try await app.auths["a"]!.send(APIRequest("GET", "/x")).status }
        await app.keys.shows(2)
        await app.keys.answer(true)
        #expect(try await u.value == 200)
    }

    /// Signed out here: nothing asks at once for the way back in, nor on the next coming to the front.
    @Test func signingOutStaysOut() async throws {
        let app = await App()
        app.gate.setOpen("a")
        let t = Task { try await app.auths["a"]!.signIn() }
        await app.keys.shows(1)
        await app.keys.answer(true)
        _ = try await t.value
        await app.auths["a"]!.signOut()
        await #expect(throws: SignInError.signedOut) { try await app.auths["a"]!.send(APIRequest("GET", "/x")) }
        app.gate.release(nil)
        await #expect(throws: SignInError.signedOut) { try await app.auths["a"]!.send(APIRequest("GET", "/x")) }
        app.gate.release("a") // opened again
        try app.gate.check("a")
        #expect(await app.keys.shown == ["a"])
    }

    /// A prompt left standing past the challenge's minute isn't sent as a wrong key.
    @Test func anOldChallengeIsNotSent() async throws {
        let s = FakeServer(), clock = TestClock(), keys = Prompts()
        await deviceLoginRoutes(s, now: { clock.now })
        let auth = WorkspaceAuth(record: Self.record("a"), transport: s, keys: keys, sessions: MemorySessionStore(), clientHeader: "app/1",
                                 gate: SignInGate(), now: { clock.now })
        let t = Task { try await auth.signIn() }
        await keys.shows(1)
        clock.advance(70)
        await keys.answer(true)
        await #expect(throws: SignInError.interrupted("the prompt stood for longer than a minute")) { try await t.value }
        #expect(await s.count("POST /login/device") == 0)
    }
}
